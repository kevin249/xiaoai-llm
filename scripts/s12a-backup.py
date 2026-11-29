"""Read S12A MTD partitions over an existing SSH alias and verify each image."""
import argparse
import hashlib
from pathlib import Path
import re
import subprocess
import sys


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("host", help="SSH alias configured for your S12A")
    parser.add_argument("directory", type=Path, help="new private output directory")
    args = parser.parse_args()
    if not re.fullmatch(r"[a-zA-Z0-9][a-zA-Z0-9_.-]*", args.host):
        parser.error("Use an SSH config alias")
    ssh = ["ssh", "-T", "-o", "StrictHostKeyChecking=yes", args.host]
    def read(command):
        return subprocess.check_output([*ssh, command], text=True).strip()
    if read("micocfg_model").upper() != "S12A":
        parser.error("Expected S12A")
    table = read("cat /proc/mtd")
    entries = re.findall(r'^mtd(\d+): ([\da-fA-F]+) [\da-fA-F]+ "([\w-]+)"$', table, re.M)
    names = [name for _, _, name in entries]
    if set(names) != {"bootloader", "tpl", "boot0", "boot1", "system0", "system1", "data"} or len(names) != 7:
        parser.error("Unexpected partition layout. Inspect /proc/mtd")
    out = args.directory.resolve()
    out.mkdir(mode=0o700, parents=True, exist_ok=False)
    (out / "mtd.txt").write_text(table + "\n", encoding="utf-8")
    with (out / "SHA256SUMS").open("x", encoding="utf-8", newline="\n") as manifest:
        for index, size, name in entries:
            device = "/dev/mtd" + index + "ro"
            partial = out / (name + ".img.partial")
            with partial.open("xb") as image:
                subprocess.run([*ssh, "cat " + device], stdout=image, check=True)
            with partial.open("rb") as image:
                digest = hashlib.file_digest(image, "sha256").hexdigest()
            if partial.stat().st_size != int(size, 16) or read("sha256sum " + device).split()[0] != digest:
                sys.exit(f"{name}: mismatch. Keep the partial file for inspection. A live data volume may change.")
            partial.rename(out / (name + ".img"))
            manifest.write(f"{digest}  {name}.img\n")
            manifest.flush()
            print(name, int(size, 16), digest, flush=True)


if __name__ == "__main__":
    main()
