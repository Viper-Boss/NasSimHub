import http.client
import io
import json
import wave
import subprocess
import threading
import unittest
from unittest.mock import patch

import asr


def body(data, model=b"whisper-1"):
    return (b'--test\r\nContent-Disposition: form-data; name="model"\r\n\r\n' +
            model + b'\r\n--test\r\nContent-Disposition: form-data; name="file"; '
            b'filename="recording.ogg"\r\nContent-Type: application/octet-stream\r\n\r\n' +
            data + b'\r\n--test--\r\n')


# Deliberately invalid placeholder. Only fake workers return successful results.
BAD = b"OggS" + b"x" * 65


class API(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        cls.server = asr.Server(("127.0.0.1", 0), asr.Handler)
        cls.thread = threading.Thread(target=cls.server.serve_forever)
        cls.thread.start()

    @classmethod
    def tearDownClass(cls):
        cls.server.shutdown()
        cls.server.server_close()
        cls.thread.join()

    def request(self, payload=None, extra=None, path="/v1/audio/transcriptions", verb="POST"):
        client = http.client.HTTPConnection(*self.server.server_address, timeout=5)
        headers = {"Content-Type": "multipart/form-data; boundary=test"}
        headers.update(extra or {})
        try:
            client.request(verb, path, payload, headers)
            res = client.getresponse()
            return res.status, json.load(res)
        finally:
            client.close()

    def test_health(self):
        self.assertEqual(self.request(path="/healthz", verb="GET"),
                         (200, {"model": asr.MODEL, "ready": True}))

    def test_go_multipart(self):
        with patch.object(asr, "worker", return_value={"text": "本机转写"}) as work:
            self.assertEqual(self.request(body(BAD)), (200, {"text": "本机转写"}))
            work.assert_called_once_with(BAD)

    def test_fail_closed(self):
        with patch.object(asr, "worker") as work:
            for k, value in (("Origin", "null"), ("Host", "example.org"),
                             ("X-Forwarded-For", "127.0.0.1"), ("Authorization", "Bearer x"),
                             ("Transfer-Encoding", "chunked"), ("Sec-Fetch-Site", "same-site")):
                self.assertEqual(self.request(body(BAD), {k: value})[0], 403)
            self.assertEqual(self.request(body(BAD), path="/file")[0], 403)
            self.assertEqual(self.request(body(BAD), {"Content-Type": "text/plain"})[0], 415)
            self.assertEqual(self.request(b"", {"Content-Length": str(asr.MAX_FILE + 16385)})[0], 413)
            self.assertEqual(self.request(body(BAD, model=b""))[0], 422)
            self.assertEqual(self.request(body(b"/etc/passwd"))[0], 422)
            with asr.BUSY:
                self.assertEqual(self.request(body(BAD))[0], 429)
            work.assert_not_called()

    def test_worker_errors(self):
        for failure, code in ((ValueError(), 422), (subprocess.TimeoutExpired([], 52), 504),
                              (subprocess.CalledProcessError(1, []), 503)):
            with patch.object(asr, "worker", side_effect=failure):
                self.assertEqual(self.request(body(BAD)), (code, {}))
        with patch.object(asr, "worker", return_value={"text": ""}):
            self.assertEqual(self.request(body(BAD)), (422, {}))
        with patch.object(asr, "worker", return_value={"text": "文" * 13000}):
            self.assertEqual(len(self.request(body(BAD))[1]["text"]), 12000)

    def test_vosk_timestamps_and_wav(self):
        note = asr.transcript([{"text": ""}, {"text": "请 回电", "result": [
            {"start": 1.1, "end": 1.3}, {"start": 1.4, "end": 2.2}]}])
        self.assertEqual(note["segments"], [{"start": 1.1, "end": 2.2, "text": "请回电"}])
        self.assertNotIn("segments", asr.transcript([{"text": "missing timings"}]))
        for rate in (8000, 16000, 44100):
            buf = io.BytesIO()
            with wave.open(buf, "wb") as wav:
                wav.setparams((1, 2, rate, 0, "NONE", "NONE"))
                wav.writeframes(b"ab" * 64)
            data = buf.getvalue()
            if rate == 44100:
                with self.assertRaises(ValueError):
                    asr.pcm_message(data)
                continue
            self.assertEqual(asr.pcm_message(data), b"ab" * (64 * 16000 // rate))
            with patch.object(asr, "worker", return_value=note):
                self.assertEqual(self.request(body(data)), (200, note))
            with self.assertRaises(ValueError):
                asr.pcm_message(data[:-2])

    def test_worker_rejects_invalid_data(self):
        self.assertEqual(self.request(body(BAD)), (422, {}))

    def test_ogg_framing(self):
        # One non-audio packet with a known Ogg checksum.
        page = bytes.fromhex("4f67675300060000000000000000000000000000000000000000010474657374")
        checksum = 0
        for value in page:
            checksum ^= value << 24
            for _ in range(8):
                checksum = ((checksum << 1) ^ (0x04C11DB7 if checksum >> 31 else 0)) & 0xffffffff
        valid = page[:22] + checksum.to_bytes(4, "little") + page[26:]
        self.assertEqual(list(asr.packets(valid)), [b"test"])
        for corrupt in (page, valid[:-1], valid * 2, valid[:-1] + b"x"):
            with self.assertRaises(ValueError):
                list(asr.packets(corrupt))


if __name__ == "__main__":
    unittest.main()
