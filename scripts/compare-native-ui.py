"""Compare deterministic reference/native PNGs without resampling the evidence.

This is a development-only Pillow helper, never an application dependency.
Pixels measure rendering differences, not interaction or platform correctness.
"""
import argparse
import json
from io import BytesIO
from pathlib import Path

from PIL import Image, ImageChops, ImageCms, ImageDraw, ImageFont, ImageStat


def srgb_image(path):
    image = Image.open(path)
    profile = image.info.get("icc_profile")
    if profile:
        # AppKit screenshots can use the current display's ICC profile while
        # WKWebView snapshots use sRGB. Compare colors, not unmatched encodings.
        image = ImageCms.profileToProfile(image, ImageCms.ImageCmsProfile(BytesIO(profile)),
                                          ImageCms.createProfile("sRGB"), outputMode="RGB")
    else:
        image = image.convert("RGB")
    return image


def compare(reference, native):
    left = srgb_image(reference)
    right = srgb_image(native)
    if left.size != right.size:
        raise ValueError(f"Mismatched raster size: {reference.name} {left.size}, {native.name} {right.size}")
    diff = ImageChops.difference(left, right)
    bands = diff.split()
    maximum = ImageChops.lighter(ImageChops.lighter(bands[0], bands[1]), bands[2])
    hist = maximum.histogram()
    count = left.width * left.height
    result = {
        "reference": reference.name,
        "native": native.name,
        "width": left.width,
        "height": left.height,
        "color_space": "sRGB (ICC profiles applied before comparison)",
        "mean_absolute_channel_error_0_to_255": sum(ImageStat.Stat(diff).mean) / 3,
        "pixels_with_all_channels_within_8_percent": 100 * sum(hist[:9]) / count,
        "pixels_with_any_channel_error_above_32_percent": 100 * sum(hist[33:]) / count,
    }
    return left, right, diff, result


def labelled_comparison(left, right, output):
    # Preview copies may be smaller; metrics above always use original rasters.
    width = min(left.width, 400)
    height = round(left.height * width / left.width)
    canvas = Image.new("RGB", (width * 2 + 36, height + 52), "#dfe5ea")
    draw = ImageDraw.Draw(canvas)
    try:
        font = ImageFont.truetype("/System/Library/Fonts/Supplemental/Arial.ttf", 16)
    except OSError:
        font = ImageFont.load_default()
    draw.text((12, 12), "Original 2.4.3 reference", font=font, fill="#1a2430")
    draw.text((width + 24, 12), "Native candidate", font=font, fill="#1a2430")
    canvas.paste(left.resize((width, height), Image.Resampling.LANCZOS), (12, 40))
    canvas.paste(right.resize((width, height), Image.Resampling.LANCZOS), (width + 24, 40))
    canvas.save(output)


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("directory", type=Path)
    options = parser.parse_args()
    results = []
    for reference in sorted(options.directory.glob("reference-*.png")):
        suffix = reference.name.removeprefix("reference-")
        native = options.directory / ("native-" + suffix)
        if not native.is_file():
            continue
        left, right, diff, result = compare(reference, native)
        results.append(result)
        labelled_comparison(left, right, options.directory / ("comparison-" + suffix))
        diff.save(options.directory / ("difference-" + suffix))
    if not results:
        raise SystemExit("No matching reference/native PNG pairs")
    destination = options.directory / "pixel-comparison.json"
    destination.write_text(json.dumps({"meaning": "Rendering-only differences; not a correctness verdict", "comparisons": results}, indent=2) + "\n")
    for result in results:
        print(f"{result['native']}: MAE={result['mean_absolute_channel_error_0_to_255']:.3f}/255, "
              f"within 8={result['pixels_with_all_channels_within_8_percent']:.2f}%")


if __name__ == "__main__":
    main()
