package main

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"image"
	"image/color"
	_ "image/png"
	"math"
	"os"
	"path/filepath"
)

func verifyIconSRGB(path string) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	if len(data) < 8 || !bytes.Equal(data[:8], []byte("\x89PNG\r\n\x1a\n")) {
		return fmt.Errorf("invalid icon PNG header: %s", path)
	}
	for offset := 8; offset+12 <= len(data); {
		length := int(binary.BigEndian.Uint32(data[offset:]))
		if length > len(data)-offset-12 {
			return fmt.Errorf("invalid icon PNG chunk: %s", path)
		}
		if string(data[offset+4:offset+8]) == "sRGB" {
			if length == 1 && data[offset+8] <= 3 {
				return nil
			}
			return fmt.Errorf("invalid sRGB icon tag: %s", path)
		}
		offset += length + 12
	}
	return fmt.Errorf("native Dock icon must carry an explicit sRGB tag: %s", path)
}

func readIconPNG(path string) (image.Image, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	bitmap, format, err := image.Decode(file)
	if err != nil {
		return nil, err
	}
	if format != "png" {
		return nil, fmt.Errorf("icon is not PNG: %s", path)
	}
	return bitmap, nil
}

func iconPixelBounds(bitmap image.Image, artwork bool) image.Rectangle {
	bounds := image.Rectangle{}
	first := true
	for y := bitmap.Bounds().Min.Y; y < bitmap.Bounds().Max.Y; y++ {
		for x := bitmap.Bounds().Min.X; x < bitmap.Bounds().Max.X; x++ {
			pixel := color.NRGBAModel.Convert(bitmap.At(x, y)).(color.NRGBA)
			if pixel.A < 128 || (artwork && min(pixel.R, pixel.G, pixel.B) > 235) {
				continue
			}
			point := image.Rect(x, y, x+1, y+1)
			if first {
				bounds = point
				first = false
			} else {
				bounds = bounds.Union(point)
			}
		}
	}
	return bounds
}

func verifyIconComposition(source, master image.Image) error {
	if master.Bounds().Dx() != 1024 || master.Bounds().Dy() != 1024 {
		return fmt.Errorf("Dock icon master must be 1024 by 1024")
	}
	if alpha := iconPixelBounds(master, false); alpha != image.Rect(100, 100, 924, 924) {
		return fmt.Errorf("Dock icon padding changed: got %v, expected (100,100)-(924,924)", alpha)
	}
	factor := min(1.0, 660.0/float64(source.Bounds().Dx()), 660.0/float64(source.Bounds().Dy()))
	width, height := int(math.Round(float64(source.Bounds().Dx())*factor)), int(math.Round(float64(source.Bounds().Dy())*factor))
	x, y := (1024-width)/2-24, (1024-height)/2
	art := iconPixelBounds(source, true)
	if art.Empty() {
		return fmt.Errorf("source icon contains no visible artwork")
	}
	expected := image.Rect(x+int(math.Round(float64(art.Min.X)*factor)), y+int(math.Round(float64(art.Min.Y)*factor)), x+int(math.Round(float64(art.Max.X)*factor)), y+int(math.Round(float64(art.Max.Y)*factor)))
	actual := iconPixelBounds(master, true)
	for i, pair := range [][2]int{{actual.Min.X, expected.Min.X}, {actual.Min.Y, expected.Min.Y}, {actual.Max.X, expected.Max.X}, {actual.Max.Y, expected.Max.Y}} {
		if difference := pair[0] - pair[1]; difference < -2 || difference > 2 {
			return fmt.Errorf("Dock artwork aspect/placement changed at edge %d: got %v, expected approximately %v", i, actual, expected)
		}
	}
	return nil
}

func verifyIconSet(sourcePath, folder string) error {
	for _, size := range []int{16, 32, 128, 256, 512} {
		for _, scale := range []int{1, 2} {
			suffix := ""
			if scale == 2 {
				suffix = "@2x"
			}
			name := fmt.Sprintf("icon_%dx%d%s.png", size, size, suffix)
			if err := verifyIconSRGB(filepath.Join(folder, name)); err != nil {
				return err
			}
			bitmap, err := readIconPNG(filepath.Join(folder, name))
			if err != nil {
				return err
			}
			if bitmap.Bounds().Dx() != size*scale || bitmap.Bounds().Dy() != size*scale {
				return fmt.Errorf("wrong icon representation size: %s", name)
			}
		}
	}
	source, err := readIconPNG(sourcePath)
	if err != nil {
		return err
	}
	master, err := readIconPNG(filepath.Join(folder, "icon_512x512@2x.png"))
	if err != nil {
		return err
	}
	return verifyIconComposition(source, master)
}
