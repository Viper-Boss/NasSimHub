"""Build on a trusted host. No third-party Python packages are needed."""
import argparse
import hashlib
import io
import tarfile
import urllib.request
import zipfile
from pathlib import Path

SOURCE = Path(__file__).resolve().parent
MODEL = "vosk-model-small-cn-0.22"
WHEEL = "vosk-0.3.45-py3-none-manylinux2014_aarch64.whl"
INPUTS = {
    WHEEL: ("https://files.pythonhosted.org/packages/a4/23/3130a69fa0bf4f5566a52e415c18cd854bf561547bb6505666a6eb1bb625/" + WHEEL,
            "54efb47dd890e544e9e20f0316413acec7f8680d04ec095c6140ab4e70262704"),
    "cn.zip": ("https://alphacephei.com/vosk/models/" + MODEL + ".zip",
               "3af8b0e7e0f835ae9d414ce5df580237a3cfb08d586c9fbbb0f7ff29ad5b14ba"),
    "Apache-2.0.txt": ("https://www.apache.org/licenses/LICENSE-2.0.txt",
                      "cfc7749b96f63bd31c3c42b5c471bf756814053e847c10f3eb003417bc523d30"),
}


def sha(data):
    return hashlib.sha256(data).hexdigest()


def build(out, offline):
    out.mkdir(parents=True, exist_ok=True)
    for name, (url, digest) in INPUTS.items():
        path = out / name
        if not path.is_file() and not offline:
            with urllib.request.urlopen(url, timeout=120) as response:
                data = response.read(64 << 20)
            if sha(data) != digest:
                raise SystemExit("Checksum failed for " + name)
            path.write_bytes(data)
        if sha(path.read_bytes()) != digest:
            raise SystemExit("Checksum failed for " + name)

    files = {n: (SOURCE / n).read_bytes().replace(b"\r\n", b"\n") for n in
             ("asr.py", "nassimhub-asr.service", "90-local-asr.conf", "install.sh",
              "rollback.sh", "README.md")}
    files["Apache-2.0.txt"] = (out / "Apache-2.0.txt").read_bytes()
    with zipfile.ZipFile(out / WHEEL) as wheel:
        files["libvosk.so"] = wheel.read("vosk/libvosk.so")
    with zipfile.ZipFile(out / "cn.zip") as model:
        for entry in model.infolist():
            if not entry.filename.startswith(MODEL + "/") or ".." in entry.filename:
                raise SystemExit("Unexpected model archive entry")
            if not entry.is_dir():
                files[entry.filename] = model.read(entry)
    files["SHA256SUMS"] = "".join(
        sha(data) + "  " + name + "\n" for name, data in sorted(files.items())).encode()
    target = out / "nassimhub-asr-arm64.tar.gz"
    with tarfile.open(target, "w:gz", compresslevel=6) as tar:
        for name, data in sorted(files.items()):
            info = tarfile.TarInfo(name)
            info.size = len(data)
            info.mode = 0o755 if name.endswith(".sh") else 0o644
            tar.addfile(info, io.BytesIO(data))
    print(sha(target.read_bytes()), target)


if __name__ == "__main__":
    parser = argparse.ArgumentParser()
    parser.add_argument("--out", type=Path, required=True)
    parser.add_argument("--offline", action="store_true")
    args = parser.parse_args()
    build(args.out, args.offline)
