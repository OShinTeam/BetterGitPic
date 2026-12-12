package imaging

import (
	"bytes"
	"image"
	"image/color"
	"image/gif"
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"github.com/gen2brain/webp"
)

func writePNG(t *testing.T, path string) {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 200, 100))
	for y := 0; y < 100; y++ {
		for x := 0; x < 200; x++ {
			img.Set(x, y, color.RGBA{uint8(x), uint8(y), 120, 255})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, buf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestConvertToWebP(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "input.png")
	writePNG(t, src)

	res, err := Convert(src, Options{Quality: 80, ConvertWebP: true, SkipIfLarger: false})
	if err != nil {
		t.Fatal(err)
	}
	if res.Ext != "webp" {
		t.Fatalf("ext = %q, want webp", res.Ext)
	}
	if len(res.Data) == 0 {
		t.Fatal("empty output")
	}
	if _, err := webp.Decode(bytes.NewReader(res.Data), webp.Options{}); err != nil {
		t.Fatalf("output is not valid webp: %v", err)
	}
}

func TestAnimatedGIFToWebM(t *testing.T) {
	// CI runner 上没有 ffmpeg，无法完成转码，这里直接跳过。
	if os.Getenv("CI") != "" {
		t.Skip("CI 环境未安装 ffmpeg，跳过动画转码测试")
	}

	dir := t.TempDir()
	src := filepath.Join(dir, "anim.gif")
	frames := make([]*image.Paletted, 3)
	palette := color.Palette{color.Black, color.White, color.RGBA{255, 0, 0, 255}}
	for i := range frames {
		frames[i] = image.NewPaletted(image.Rect(0, 0, 48, 48), palette)
		for j := range frames[i].Pix {
			frames[i].Pix[j] = uint8(i % len(palette))
		}
	}
	var buf bytes.Buffer
	if err := gif.EncodeAll(&buf, &gif.GIF{Image: frames, Delay: []int{10, 10, 10}}); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(src, buf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}

	res, err := Convert(src, Options{AnimatedWebM: true, VideoMaxEdge: 48, VideoCRF: 40})
	if err != nil {
		t.Fatal(err)
	}
	if res.Ext != "webm" {
		t.Fatalf("ext = %q, want webm", res.Ext)
	}
	if len(res.Data) < 4 || !bytes.Equal(res.Data[:4], []byte{0x1a, 0x45, 0xdf, 0xa3}) {
		t.Fatal("output is not a WebM/EBML file")
	}
}
