"""Decode one U-Boot md.b partition capture and check its length and SHA-256."""
import argparse
import hashlib
import os
from pathlib import Path
import re
import tempfile

SIZES = {name: mib << 20 for name, mib in (
    ("bootloader", 2), ("tpl", 8), ("boot0", 8), ("boot1", 8),
    ("system0", 32), ("system1", 32), ("data", 32),
)}
ROW = re.compile(rb"^\s*([0-9a-fA-F]{8,16}):")
HEX = re.compile(rb"(?: [0-9a-fA-F]{2}){16}")


def decode(source, dest, base, size):
    digest = hashlib.sha256()
    count = 0
    for line_number, line in enumerate(source, 1):
        match = ROW.match(line)
        if match is None:
            continue
        address = int(match[1], 16)
        if address != base + count or count >= size:
            raise ValueError(f"unexpected row address at line {line_number}: {address:#x}")
        rest = line[match.end():].rstrip(b"\r\n")
        columns = rest[:48]
        if not HEX.fullmatch(columns) or (rest[48:] and not rest[48:].startswith(b" ")):
            raise ValueError(f"invalid md.b row at line {line_number}")
        block = bytes.fromhex(columns.decode("ascii"))
        dest.write(block)
        digest.update(block)
        count += len(block)
    if count != size:
        raise ValueError(f"expected {size} bytes, received {count}")
    return digest.hexdigest()


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("partition", choices=SIZES)
    parser.add_argument("capture", type=Path, help="raw ASCII terminal log of one md.b command")
    parser.add_argument("output", type=Path, help="new image path on NTFS or another hard-link-capable filesystem")
    parser.add_argument("--ram", type=lambda s: int(s, 16), required=True, help="md.b start address, hex")
    parser.add_argument("--sha256", help="expected digest from an independent read or trusted input image")
    args = parser.parse_args()
    size = SIZES[args.partition]
    if args.ram < 0 or args.ram + size > 2**64:
        parser.error("invalid RAM interval")
    if args.sha256 and not re.fullmatch(r"[0-9a-fA-F]{64}", args.sha256):
        parser.error("expected a 64-digit hexadecimal SHA-256")
    if args.output.exists():
        parser.error("choose a new output filename")
    partial = None
    try:
        with args.capture.open("rb") as source:
            with tempfile.NamedTemporaryFile(dir=args.output.parent, delete=False) as dest:
                partial = Path(dest.name)
                digest = decode(source, dest, args.ram, size)
                if args.sha256 and digest != args.sha256.lower():
                    raise ValueError("SHA-256 mismatch")
                dest.flush()
                os.fsync(dest.fileno())
        os.link(partial, args.output)
    except (ValueError, OSError) as error:
        parser.exit(1, f"{error}\n")
    finally:
        if partial is not None:
            partial.unlink(missing_ok=True)
    print(f"{args.partition}: {size} bytes")
    print(f"{digest}  {args.output.name}")


if __name__ == "__main__":
    main()
