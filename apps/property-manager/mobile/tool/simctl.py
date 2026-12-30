"""Run one simulator command within its retry budget."""
import subprocess
import sys


def run(argv):
    seconds = float(argv[0])
    try:
        return subprocess.run(["xcrun", "simctl", *argv[1:]], timeout=seconds).returncode
    except subprocess.TimeoutExpired:
        print(f"Simulator {argv[1]} exceeded {seconds:g} seconds", file=sys.stderr)
        return 124


if __name__ == "__main__":
    sys.exit(run(sys.argv[1:]))

