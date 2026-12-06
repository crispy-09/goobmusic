#!/usr/bin/env python3
"""Copies libmpv and every library it needs from Homebrew into <app>/Contents/Frameworks and points the app at them.

macOS's hardened runtime only loads libraries signed by the app's own team, so a signed GoobMusic can't load the
Homebrew copy of libmpv in place (dyld: "different Team IDs"). Bundled and re-signed with the team identity (by
sign-macos.sh), they load without a library-validation exception, and the app no longer depends on Homebrew.

    scripts/bundle_libmpv.py path/to/GoobMusic.app
"""
import os
import plistlib
import shutil
import subprocess
import sys

PREFIXES = ("/opt/homebrew/", "/usr/local/")


def deps(path):
    out = subprocess.run(["otool", "-L", path], capture_output=True, text=True, check=True).stdout.splitlines()[1:]
    return [line.strip().split(" (")[0] for line in out]


def rpaths(path):
    out = subprocess.run(["otool", "-l", path], capture_output=True, text=True, check=True).stdout.splitlines()
    found = []
    for i, line in enumerate(out):
        if line.strip() == "cmd LC_RPATH":
            found.append(out[i + 2].strip().split(" ")[1])
    return found


def resolve(dep, owner):
    if dep.startswith(PREFIXES):
        return os.path.realpath(dep)
    if dep.startswith("@rpath/"):
        for rp in rpaths(owner):
            rp = rp.replace("@loader_path", os.path.dirname(owner))
            cand = os.path.join(rp, dep[len("@rpath/"):])
            if os.path.exists(cand):
                return os.path.realpath(cand)
    if dep.startswith("@loader_path/"):
        return os.path.realpath(os.path.join(os.path.dirname(owner), dep[len("@loader_path/"):]))
    return None


def main():
    app = sys.argv[1]
    with open(os.path.join(app, "Contents", "Info.plist"), "rb") as f:
        exe = os.path.join(app, "Contents", "MacOS", plistlib.load(f)["CFBundleExecutable"])
    if not os.path.isfile(exe):
        sys.exit(f"no executable at {exe}")
    fw = os.path.join(app, "Contents", "Frameworks")
    os.makedirs(fw, exist_ok=True)

    # every library reachable from the executable that lives outside the system
    names = {}  # real path -> name in Frameworks
    todo = [(d, exe) for d in deps(exe)]
    while todo:
        dep, owner = todo.pop()
        real = resolve(dep, owner)
        if not real or real in names:
            continue
        name = os.path.basename(dep)
        if name in names.values():
            other = next(r for r, n in names.items() if n == name)
            sys.exit(f"two different libraries are both named {name}: {other} and {real}")
        names[real] = name
        todo += [(d, real) for d in deps(real)[1:]]

    def rewrite(target, original_owner):
        for dep in deps(target):
            real = resolve(dep, original_owner)
            if real in names:
                subprocess.run(["install_name_tool", "-change", dep, "@rpath/" + names[real], target],
                               check=True, capture_output=True)

    for real, name in names.items():
        dst = os.path.join(fw, name)
        shutil.copyfile(real, dst)
        os.chmod(dst, 0o755)
        subprocess.run(["install_name_tool", "-id", "@rpath/" + name, dst], check=True, capture_output=True)
        rewrite(dst, real)
        for rp in rpaths(dst):
            subprocess.run(["install_name_tool", "-delete_rpath", rp, dst], capture_output=True)
        subprocess.run(["install_name_tool", "-add_rpath", "@loader_path", dst], capture_output=True)
    rewrite(exe, exe)
    if "@executable_path/../Frameworks" not in rpaths(exe):
        subprocess.run(["install_name_tool", "-add_rpath", "@executable_path/../Frameworks", exe], check=True)
    size = sum(os.path.getsize(os.path.join(fw, n)) for n in os.listdir(fw))
    print(f"bundled {len(names)} libraries ({size / 1e6:.0f} MB)")


main()
