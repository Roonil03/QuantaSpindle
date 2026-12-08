"""Download and verify the published hedging JSONL from its GitHub PR comments."""

import argparse
import base64
import gzip
import hashlib
import json
import re
import urllib.request
from pathlib import Path


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("manifest", type=Path)
    parser.add_argument("output", type=Path)
    args = parser.parse_args()
    manifest = json.loads(args.manifest.read_text(encoding="utf-8"))
    chunks = []
    for comment in manifest["comment_ids"]:
        url = f"https://api.github.com/repos/Roonil03/QuantaSpindle/issues/comments/{int(comment)}"
        with urllib.request.urlopen(url, timeout=45) as response:
            body = json.load(response)["body"]
        block = re.search(r"```base64\s+([A-Za-z0-9+/=\s]+?)\s*```", body)
        if block is None:
            raise ValueError(f"Missing data block in comment {comment}")
        chunks.append("".join(block[1].split()))

    raw = gzip.decompress(base64.b64decode("".join(chunks), validate=True))
    if hashlib.sha256(raw).hexdigest() != manifest["sha256"]:
        raise ValueError("JSONL checksum mismatch")
    if len(raw.splitlines()) != manifest["records"]:
        raise ValueError("JSONL record count mismatch")
    args.output.parent.mkdir(parents=True, exist_ok=True)
    args.output.write_bytes(raw)
    print(f"{manifest['records']} records verified: {manifest['sha256']}")


if __name__ == "__main__":
    main()
