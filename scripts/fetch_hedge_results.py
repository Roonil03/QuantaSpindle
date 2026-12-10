"""Download and verify the published hedging JSONL from its GitHub PR comments."""

import argparse
import base64
import gzip
import hashlib
import json
import re
import tempfile
import time
import urllib.request
import zlib
from pathlib import Path


COMMENT_API = "https://api.github.com/repos/Roonil03/QuantaSpindle/issues/comments/"
MAX_MANIFEST_BYTES = 16 * 1024
MAX_COMMENT_COUNT = 64
MAX_COMMENT_RESPONSE_BYTES = 256 * 1024
MAX_DOWNLOAD_BYTES = 8 * 1024 * 1024
MAX_COMPRESSED_BYTES = 4 * 1024 * 1024
MAX_JSONL_BYTES = 16 * 1024 * 1024
MAX_RECORD_COUNT = 4096
STREAM_CHUNK_BYTES = 64 * 1024
REQUEST_TIMEOUT_SECONDS = 15
DOWNLOAD_TIMEOUT_SECONDS = 120


def read_manifest(path):
    with path.open("rb") as source:
        data = source.read(MAX_MANIFEST_BYTES + 1)
    if len(data) > MAX_MANIFEST_BYTES:
        raise ValueError("Manifest exceeds the size limit")

    manifest = json.loads(data.decode("utf-8"))
    if not isinstance(manifest, dict):
        raise ValueError("Manifest must be a JSON object")
    for field, limit in (("bytes", MAX_JSONL_BYTES), ("records", MAX_RECORD_COUNT)):
        value = manifest.get(field)
        if type(value) is not int or not 0 <= value <= limit:
            raise ValueError(f"Manifest {field} must be an integer from 0 to {limit}")
    digest = manifest.get("sha256")
    if not isinstance(digest, str) or re.fullmatch(r"[0-9a-f]{64}", digest) is None:
        raise ValueError("Manifest sha256 must contain 64 lowercase hexadecimal digits")
    comment_ids = manifest.get("comment_ids")
    if not isinstance(comment_ids, list) or not 1 <= len(comment_ids) <= MAX_COMMENT_COUNT:
        raise ValueError(f"Manifest comment_ids must list 1 to {MAX_COMMENT_COUNT} comments")
    if any(type(comment_id) is not int or not 1 <= comment_id < 2**63 for comment_id in comment_ids):
        raise ValueError("Manifest comment IDs must be positive 64-bit integers")
    return manifest


def read_comment(comment_id, download_budget, deadline):
    timeout = min(REQUEST_TIMEOUT_SECONDS, deadline - time.monotonic())
    if timeout <= 0:
        raise TimeoutError("Comment download timed out")
    limit = min(download_budget, MAX_COMMENT_RESPONSE_BYTES)
    data = bytearray()
    with urllib.request.urlopen(f"{COMMENT_API}{comment_id}", timeout=timeout) as response:
        while True:
            if time.monotonic() >= deadline:
                raise TimeoutError("Comment download timed out")
            chunk = response.read1(min(STREAM_CHUNK_BYTES, limit - len(data) + 1))
            if not chunk:
                break
            data.extend(chunk)
            if len(data) > limit:
                if download_budget < MAX_COMMENT_RESPONSE_BYTES:
                    raise ValueError("Combined comment responses exceed the download limit")
                raise ValueError(f"Comment {comment_id} response exceeds the size limit")

    comment = json.loads(data)
    body = comment.get("body") if isinstance(comment, dict) else None
    if not isinstance(body, str):
        raise ValueError(f"Comment {comment_id} has no text body")
    opening = re.search(r"```base64\s", body)
    if opening is not None:
        end = body.find("```", opening.end())
        if end != -1:
            payload = "".join(body[opening.end():end].split())
            if payload:
                return payload.encode("ascii"), len(data)
    raise ValueError(f"Missing data block in comment {comment_id}")


def download_comments(comment_ids, compressed):
    deadline = time.monotonic() + DOWNLOAD_TIMEOUT_SECONDS
    download_budget = MAX_DOWNLOAD_BYTES
    compressed_size = 0
    remainder = b""
    padded = False
    for comment_id in comment_ids:
        if padded:
            raise ValueError("Unexpected data after base64 padding")
        payload, received = read_comment(comment_id, download_budget, deadline)
        download_budget -= received
        payload = remainder + payload
        end = len(payload) - len(payload) % 4
        complete, remainder = payload[:end], payload[end:]
        padding = complete.find(b"=")
        if padding != -1:
            if padding < end - 2 or remainder:
                raise ValueError("Unexpected data after base64 padding")
            padded = True
        data = base64.b64decode(complete, validate=True)
        compressed_size += len(data)
        if compressed_size > MAX_COMPRESSED_BYTES:
            raise ValueError("Compressed archive exceeds the size limit")
        compressed.write(data)
    if remainder:
        raise ValueError("Incomplete base64 data")


def unpack_verified_results(compressed, destination, manifest):
    expected_bytes = manifest["bytes"]
    expected_records = manifest["records"]
    digest = hashlib.sha256()
    size = 0
    records = 0
    last_byte = b""
    with gzip.GzipFile(fileobj=compressed, mode="rb") as archive:
        while chunk := archive.read1(min(STREAM_CHUNK_BYTES, expected_bytes - size + 1)):
            size += len(chunk)
            if size > expected_bytes:
                raise ValueError("JSONL exceeds the declared byte count")
            # Count CR, LF and CRLF as bytes.splitlines() does, including across reads.
            records += chunk.count(b"\r") + chunk.count(b"\n") - chunk.count(b"\r\n")
            if last_byte == b"\r" and chunk.startswith(b"\n"):
                records -= 1
            last_byte = chunk[-1:]
            if records > expected_records:
                raise ValueError("JSONL record count mismatch")
            digest.update(chunk)
            destination.write(chunk)

    if size != expected_bytes:
        raise ValueError("JSONL byte count mismatch")
    if last_byte and last_byte not in (b"\r", b"\n"):
        records += 1
    if records != expected_records:
        raise ValueError("JSONL record count mismatch")
    if digest.hexdigest() != manifest["sha256"]:
        raise ValueError("JSONL checksum mismatch")


def fetch_results(manifest_path, output):
    manifest = read_manifest(manifest_path)
    staged = None
    try:
        with tempfile.TemporaryFile() as compressed:
            download_comments(manifest["comment_ids"], compressed)
            compressed.seek(0)
            output.parent.mkdir(parents=True, exist_ok=True)
            with tempfile.NamedTemporaryFile(
                dir=output.parent, prefix=".hedge-results-", delete=False
            ) as destination:
                staged = Path(destination.name)
                unpack_verified_results(compressed, destination, manifest)
        staged.replace(output)
        staged = None
    finally:
        if staged is not None:
            staged.unlink(missing_ok=True)
    return manifest


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("manifest", type=Path)
    parser.add_argument("output", type=Path)
    args = parser.parse_args()
    try:
        manifest = fetch_results(args.manifest, args.output)
    except (OSError, ValueError, EOFError, RecursionError, zlib.error) as error:
        parser.error(str(error))
    print(f"{manifest['records']} records verified: {manifest['sha256']}")


if __name__ == "__main__":
    main()
