"""Loopback-only transcriber for NasSimHub Ogg Opus recording segments."""
import ctypes as c
import io
import json
import wave
import os
import re
import struct
import subprocess
import sys
import threading
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
from pathlib import Path

ROOT = Path(__file__).resolve().parent
MODEL = "vosk-model-small-cn-0.22"
PORT = 18089
MAX_FILE = 24 << 20
MAX_TEXT = 12000
BUSY = threading.BoundedSemaphore(1)


def crc_item(value):
    value <<= 24
    for _ in range(8):
        value = ((value << 1) ^ (0x04C11DB7 if value & 0x80000000 else 0)) & 0xFFFFFFFF
    return value


CRC = tuple(map(crc_item, range(256)))


def packets(data):
    # One logical stream. NasSimHub uses Pion with a final EOS page.
    offset = sequence = 0
    packet = bytearray()
    while offset < len(data):
        header = data[offset:offset + 27]
        if len(header) != 27 or header[:5] != b"OggS\0":
            raise ValueError
        flags = header[5]
        if not sequence:
            serial = header[14:18]
        if (flags & ~7 or bool(flags & 1) != bool(packet)
                or bool(flags & 2) != (sequence == 0)
                or header[14:18] != serial
                or struct.unpack_from("<I", header, 18)[0] != sequence):
            raise ValueError
        sequence += 1
        pos = offset + 27 + header[26]
        sizes = data[offset + 27:pos]
        end = pos + sum(sizes)
        if not sizes or end > len(data) or bool(flags & 4) != (end == len(data)):
            raise ValueError
        checksum = 0
        for value in header[:22] + bytes(4) + data[offset + 26:end]:
            checksum = ((checksum << 8) & 0xFFFFFFFF) ^ CRC[(checksum >> 24) ^ value]
        if checksum != struct.unpack_from("<I", header, 22)[0]:
            raise ValueError
        for n in sizes:
            packet.extend(data[pos:pos + n])
            pos += n
            if len(packet) > 65536:
                raise ValueError
            if n < 255:
                yield bytes(packet)
                packet.clear()
        offset = end
    if packet:
        raise ValueError


def bind(lib, name, result, *args):
    func = getattr(lib, name)
    func.argtypes = args
    func.restype = result
    return func


def pcm_message(data):
    # Only NAS-generated, uncompressed mono messages. Keep the worker's
    # memory bound independent of any untrusted WAV header declarations.
    with wave.open(io.BytesIO(data), "rb") as wav:
        rate = wav.getframerate()
        if (rate not in (8000, 16000) or wav.getnchannels() != 1 or
                wav.getsampwidth() != 2 or wav.getcomptype() != "NONE" or
                not 0 < wav.getnframes() <= rate * 3600):
            raise ValueError
        samples = wav.readframes(wav.getnframes())
        if len(samples) != wav.getnframes() * 2:
            raise ValueError
        if rate == 16000:
            return samples
        # Repeat each sample for the recognizer's 16 kHz input.
        result = bytearray(2 * len(samples))
        result[::4] = result[2::4] = samples[::2]
        result[1::4] = result[3::4] = samples[1::2]
        return bytes(result)


def transcript(results):
    parts, cues = [], []
    for result in results:
        text = re.sub(r"(?<=[\u3400-\u9fff]) +(?=[\u3400-\u9fff])", "", result["text"].strip())
        if not text:
            continue
        parts.append(text)
        words = result.get("result")
        if words:
            cues.append({"text": text, "start": words[0]["start"], "end": words[-1]["end"]})
    text = "\n".join(parts)
    out = {"text": text[:MAX_TEXT]}
    if len(text) <= MAX_TEXT and 0 < len(cues) == len(parts) <= 1000:
        out["segments"] = cues
    return out


def recognize(data):
    # Called in a disposable process. No filename, paths, options or model
    # selectors from the request ever reach either native library.
    pcm = pcm_message(data) if data and data.startswith(b"RIFF") else None
    if data is not None and pcm is None:
        stream = packets(data)
        head = next(stream, b"")
        if (len(head) != 19 or head[:9] != b"OpusHead\x01" or head[9] not in (1, 2)
                or head[18] != 0 or not next(stream, b"").startswith(b"OpusTags")):
            raise ValueError
        skip = struct.unpack_from("<H", head, 10)[0] // 3
    ptr, integer, string = c.c_void_p, c.c_int, c.c_char_p
    opus = c.CDLL("libopus.so.0")
    vosk = c.CDLL(str(ROOT / "libvosk.so"))
    bind(vosk, "vosk_set_log_level", None, integer)(-1)
    create = bind(opus, "opus_decoder_create", ptr, integer, integer, c.POINTER(integer))
    decode = bind(opus, "opus_decode", integer, ptr, string, integer, ptr, integer, integer)
    accept = bind(vosk, "vosk_recognizer_accept_waveform", integer, ptr, string, integer)
    partial = bind(vosk, "vosk_recognizer_result", string, ptr)
    final = bind(vosk, "vosk_recognizer_final_result", string, ptr)
    error = integer()
    decoder = create(16000, 1, c.byref(error))
    if not decoder or error.value:
        raise RuntimeError
    model = bind(vosk, "vosk_model_new", ptr, string)(os.fsencode(ROOT / MODEL))
    if not model:
        raise RuntimeError
    rec = bind(vosk, "vosk_recognizer_new", ptr, ptr, c.c_float)(model, 16000)
    if not rec:
        raise RuntimeError
    if data is None:
        return "ready"
    bind(vosk, "vosk_recognizer_set_words", None, ptr, integer)(rec, 1)
    samples = (c.c_int16 * 1920)()  # At most 120 ms per Opus packet.
    pending = bytearray()
    total = 0
    results = []

    def feed():
        code = accept(rec, bytes(pending), len(pending))
        if code < 0:
            raise RuntimeError
        if code:
            results.append(json.loads(partial(rec)))
        pending.clear()

    if pcm is not None:
        total = len(pcm) // 2
        for pos in range(0, len(pcm), 8000):
            pending.extend(pcm[pos:pos + 8000])
            feed()
        stream = ()
    for packet in stream:
        if not packet:
            raise ValueError
        n = decode(decoder, packet, len(packet), samples, len(samples), 0)
        if n <= 0:
            raise ValueError
        total += n
        if total > 16000 * 3600:
            raise ValueError
        discard = min(skip, n)
        skip -= discard
        pending.extend(bytes(samples)[2 * discard:2 * n])
        if len(pending) >= 8000:
            feed()
    if pending:
        feed()
    if not total:
        raise ValueError
    results.append(json.loads(final(rec)))
    return json.dumps(transcript(results), ensure_ascii=False)


def worker(data=None):
    run = subprocess.run(
        [sys.executable, "-IB", str(ROOT / "asr.py"), "--check" if data is None else "--worker"],
        input=data, stdout=subprocess.PIPE, stderr=subprocess.DEVNULL,
        timeout=52, cwd=ROOT, env={"OMP_NUM_THREADS": "1", "OPENBLAS_NUM_THREADS": "1"})
    if run.returncode == 2:
        raise ValueError
    run.check_returncode()
    raw = run.stdout.decode("utf-8")
    return raw if data is None else json.loads(raw)


def multipart(body, boundary):
    # Accept the two fields produced by Go's multipart.Writer. No temp files.
    parts = body.split(b"--" + boundary, 3)
    if len(parts) != 4 or parts[0] or parts[3] != b"--\r\n":
        raise ValueError
    fields = {}
    for part in parts[1:3]:
        if not part.startswith(b"\r\n") or not part.endswith(b"\r\n"):
            raise ValueError
        headers, sep, content = part[2:-2].partition(b"\r\n\r\n")
        if not sep or len(headers) > 4096:
            raise ValueError
        found = re.findall(rb'(?im)^Content-Disposition: form-data; name="(model|file)"(?:; filename="[^"\r\n]*")?\r?$', headers)
        if len(found) != 1 or found[0] in fields:
            raise ValueError
        fields[found[0]] = content
    audio = fields.get(b"file", b"")
    if (not re.fullmatch(rb"[a-zA-Z0-9_./:-]{1,128}", fields.get(b"model", b""))
            or not 64 <= len(audio) <= MAX_FILE or not audio.startswith((b"OggS", b"RIFF"))):
        raise ValueError
    return audio


class Handler(BaseHTTPRequestHandler):
    timeout = 4

    def log_message(self, *args):
        pass

    def reply(self, status, payload):
        raw = json.dumps(payload, ensure_ascii=False).encode("utf-8")
        self.send_response(status)
        self.send_header("Content-Type", "application/json")
        self.send_header("Cache-Control", "no-store")
        self.send_header("Content-Length", str(len(raw)))
        self.send_header("Connection", "close")
        self.end_headers()
        self.wfile.write(raw)

    def local(self):
        return (self.headers.get_all("Host") == ["127.0.0.1:%d" % self.server.server_port]
                and not any(k in self.headers for k in
                            ("Origin", "Sec-Fetch-Site", "Referer", "Authorization",
                             "Transfer-Encoding", "X-Forwarded-For", "Forwarded")))

    def do_GET(self):
        if self.path == "/healthz" and self.local():
            return self.reply(200, {"model": MODEL, "ready": True})
        self.reply(403, {})

    def do_POST(self):
        if not self.local() or self.path != "/v1/audio/transcriptions":
            return self.reply(403, {})
        length = self.headers.get_all("Content-Length", [])
        types = self.headers.get_all("Content-Type", [])
        if len(length) != 1 or not re.fullmatch("[0-9]{1,9}", length[0]) or len(types) != 1:
            return self.reply(400, {})
        size = int(length[0])
        if size > MAX_FILE + 16384:
            return self.reply(413, {})
        match = re.fullmatch(r'multipart/form-data; boundary=([a-zA-Z0-9_-]{1,70})', types[0])
        if not match:
            return self.reply(415, {})
        if not BUSY.acquire(False):
            return self.reply(429, {})
        try:
            data = self.rfile.read(size)
            if len(data) != size:
                raise ValueError
            clip = multipart(data, match[1].encode("ascii"))
            del data
            result = worker(clip)
            if not result["text"].strip():
                return self.reply(422, {})
            result["text"] = result["text"][:MAX_TEXT]
            self.reply(200, result)
        except ValueError:
            self.reply(422, {})
        except subprocess.TimeoutExpired:
            self.reply(504, {})
        except subprocess.CalledProcessError:
            self.reply(503, {})
        finally:
            BUSY.release()


class Server(ThreadingHTTPServer):
    # Bound idle connections before starting threads, including slow headers.
    slots = threading.BoundedSemaphore(8)

    def process_request(self, request, client_address):
        if not self.slots.acquire(False):
            self.shutdown_request(request)
            return
        try:
            super().process_request(request, client_address)
        except Exception:
            self.slots.release()
            raise

    def process_request_thread(self, request, client_address):
        try:
            super().process_request_thread(request, client_address)
        finally:
            self.slots.release()

    def handle_error(self, request, client_address):
        pass  # Never include content from client exceptions in logs.


if __name__ == "__main__":
    if len(sys.argv) == 1:
        if worker() != "ready":
            raise SystemExit("model check failed")
        Server(("127.0.0.1", PORT), Handler).serve_forever()
    elif sys.argv[1] in ("--worker", "--check"):
        try:
            text = recognize(None if sys.argv[1] == "--check" else sys.stdin.buffer.read(MAX_FILE + 1))
            sys.stdout.buffer.write(text.encode("utf-8"))
        except (ValueError, wave.Error, EOFError):
            raise SystemExit(2)
    else:
        raise SystemExit(1)
