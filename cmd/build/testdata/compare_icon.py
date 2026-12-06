"""Compare the native icon with the exact v2.4.3 Pillow + sips composition.

Development-only visual check; Pillow is not required by the native build.
Usage: python3 cmd/build/testdata/compare_icon.py SOURCE NATIVE_ICONSET OUTPUT
       [--before OLD_NATIVE_ICONSET]
All generated images and metrics are placed in the explicit OUTPUT directory.
"""
import argparse
import json
import math
import subprocess
import tempfile
from io import BytesIO
from pathlib import Path
from PIL import Image, ImageChops, ImageCms, ImageDraw, ImageStat


SRGB = ImageCms.createProfile("sRGB")


def color_profile(image):
    icc = image.info.get("icc_profile")
    if icc:
        profile = ImageCms.ImageCmsProfile(BytesIO(icc))
        return {"kind": "ICC", "name": ImageCms.getProfileName(profile).strip(), "bytes": len(icc)}
    if "srgb" in image.info:
        return {"kind": "PNG sRGB", "rendering_intent": image.info["srgb"]}
    if "gamma" in image.info or "chromaticity" in image.info:
        return {"kind": "PNG gamma/chromaticity", "gamma": image.info.get("gamma"), "chromaticity": image.info.get("chromaticity")}
    return {"kind": "untagged", "interpretation": "legacy artwork assumed sRGB"}


def normalized_srgb(image):
    rgba = image.convert("RGBA")
    icc = image.info.get("icc_profile")
    if not icc:
        return rgba
    converted = ImageCms.profileToProfile(
        image.convert("RGB"), ImageCms.ImageCmsProfile(BytesIO(icc)), SRGB,
        outputMode="RGB", renderingIntent=0,
    ).convert("RGBA")
    converted.putalpha(rgba.getchannel("A"))
    return converted


def icns_profiles(filename):
    data = filename.read_bytes()
    if data[:4] != b"icns" or int.from_bytes(data[4:8], "big") != len(data):
        raise ValueError("Invalid ICNS container")
    offset, entries = 8, {}
    while offset < len(data):
        kind = data[offset:offset + 4].decode("ascii")
        length = int.from_bytes(data[offset + 4:offset + 8], "big")
        if length < 8 or offset + length > len(data):
            raise ValueError("Invalid ICNS entry")
        payload = data[offset + 8:offset + length]
        offset += length
        if payload.startswith(b"\x89PNG\r\n\x1a\n"):
            image = Image.open(BytesIO(payload))
            entries[kind] = {"format": "PNG", "size": list(image.size), "color_profile": color_profile(image)}
        elif kind in ("ic04", "ic05"):
            entries[kind] = {"format": "legacy ARGB", "color_profile": {"kind": "no per-image ICC in this representation"}}
    return entries


def original_master(source):
    # Copied from 52b60cc:scripts/build-mac-app.sh, unchanged geometry/filter.
    canvas = Image.new("RGBA", (1024, 1024), (0, 0, 0, 0))
    background = Image.new("RGBA", (1024, 1024), (0, 0, 0, 0))
    ImageDraw.Draw(background).rounded_rectangle(
        [(100, 100), (923, 923)], 185, fill=(255, 255, 255, 255)
    )
    canvas.alpha_composite(background)
    artwork = Image.open(source).convert("RGBA")
    artwork.thumbnail((660, 660), Image.Resampling.LANCZOS)
    x, y = (1024 - artwork.width) // 2 - 24, (1024 - artwork.height) // 2
    canvas.alpha_composite(artwork, (x, y))
    return canvas, {"artwork_size": list(artwork.size), "artwork_position": [x, y]}


def colored_bounds(image):
    image = image.convert("RGBA")
    mask = Image.new("L", image.size)
    mask.putdata([255 if a >= 128 and max(r, g, b) - min(r, g, b) >= 20 else 0
                  for r, g, b, a in image.getdata()])
    return mask.getbbox()


def visible(image, background=(240, 240, 240), normalize=True):
    result = Image.new("RGBA", image.size, background + (255,))
    result.alpha_composite(normalized_srgb(image) if normalize else image.convert("RGBA"))
    return result.convert("RGB")


def compare(reference, candidate):
    difference = ImageChops.difference(visible(reference), visible(candidate))
    stats = ImageStat.Stat(difference)
    raw = ImageStat.Stat(ImageChops.difference(visible(reference, normalize=False), visible(candidate, normalize=False)))
    return {
        "comparison_color_space": "sRGB (embedded ICC converted before comparison)",
        "reference_color_profile": color_profile(reference),
        "candidate_color_profile": color_profile(candidate),
        "rgb_mean_absolute_error_0_255": sum(stats.mean) / 3,
        "rgb_root_mean_square_error_0_255": math.sqrt(sum(v*v for v in stats.rms) / 3),
        "raw_rgb_mean_absolute_error_0_255": sum(raw.mean) / 3,
        "reference_alpha_bounds": reference.getchannel("A").getbbox(),
        "candidate_alpha_bounds": candidate.getchannel("A").getbbox(),
        "reference_colored_bounds": colored_bounds(reference),
        "candidate_colored_bounds": colored_bounds(candidate),
    }


def main():
    parser = argparse.ArgumentParser()
    parser.add_argument("source", type=Path)
    parser.add_argument("native", type=Path)
    parser.add_argument("output", type=Path)
    parser.add_argument("--before", type=Path)
    args = parser.parse_args()
    args.output.mkdir(parents=True, exist_ok=True)
    master, geometry = original_master(args.source)
    reference_file = args.output / "v2.4.3-reference.png"
    master.save(reference_file)
    reference_set = args.output / "reference.iconset"
    reference_set.mkdir(exist_ok=True)
    report = {"source_commit": "52b60cc", "source_script": "scripts/build-mac-app.sh", "color_policy": "Embedded ICC is converted to sRGB; untagged legacy source is assumed sRGB. Native PNGs must carry an explicit sRGB tag.", **geometry, "sizes": {}}
    for size in (16, 32, 128, 256, 512):
        for scale in (1, 2):
            pixels = size * scale
            filename = f"icon_{size}x{size}{'@2x' if scale == 2 else ''}.png"
            reference = reference_set / filename
            subprocess.run(["/usr/bin/sips", "-z", str(pixels), str(pixels), str(reference_file), "--out", str(reference)], check=True, stdout=subprocess.DEVNULL)
            old, new = Image.open(reference).convert("RGBA"), Image.open(args.native / filename).convert("RGBA")
            metrics = {"after": compare(old, new)}
            if args.before:
                metrics["before"] = compare(old, Image.open(args.before / filename).convert("RGBA"))
            report["sizes"][str(pixels)] = metrics
    reference_icns, native_icns = args.output / "reference.icns", args.output / "native.icns"
    for iconset, icns in ((reference_set, reference_icns), (args.native, native_icns)):
        subprocess.run(["/usr/bin/iconutil", "-c", "icns", str(iconset), "-o", str(icns)], check=True)
    report["icns_profiles"] = {"reference": icns_profiles(reference_icns), "native": icns_profiles(native_icns)}
    if not all(entry["color_profile"]["kind"] == "PNG sRGB" for entry in report["icns_profiles"]["native"].values() if entry["format"] == "PNG"):
        raise ValueError("A PNG representation inside the native ICNS lost its explicit sRGB tag")
    report["icns_roundtrip"] = {}
    with tempfile.TemporaryDirectory(prefix="kobashi-icon-icns-") as temporary:
        reference_roundtrip, native_roundtrip = Path(temporary) / "reference.iconset", Path(temporary) / "native.iconset"
        for icns, iconset in ((reference_icns, reference_roundtrip), (native_icns, native_roundtrip)):
            subprocess.run(["/usr/bin/iconutil", "-c", "iconset", str(icns), "-o", str(iconset)], check=True)
        for old_file in sorted(reference_roundtrip.glob("*.png")):
            reference = Image.open(old_file).convert("RGBA")
            candidate = Image.open(native_roundtrip / old_file.name).convert("RGBA")
            report["icns_roundtrip"][old_file.name] = compare(reference, candidate)
    panels = [("v2.4.3 reference", master)]
    if args.before:
        panels.append(("Before: stretched", Image.open(args.before / "icon_512x512@2x.png").convert("RGBA")))
    panels.append(("After: native", Image.open(args.native / "icon_512x512@2x.png").convert("RGBA")))
    sheet = Image.new("RGB", (320 * len(panels), 356), (240, 240, 240))
    draw = ImageDraw.Draw(sheet)
    for i, (title, picture) in enumerate(panels):
        sheet.paste(visible(picture).resize((320, 320), Image.Resampling.LANCZOS), (i * 320, 28))
        draw.text((i * 320 + 12, 8), title, fill=(35, 35, 35))
    sheet.save(args.output / "comparison.png")
    (args.output / "metrics.json").write_text(json.dumps(report, indent=2) + "\n")
    print(json.dumps(report, indent=2))


if __name__ == "__main__":
    main()
