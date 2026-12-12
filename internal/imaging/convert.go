package imaging

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"image"
	"image/gif"
	"image/jpeg"
	"image/png"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/disintegration/imaging"
	"github.com/gen2brain/webp"
)

// Options controls image compression and conversion.
type Options struct {
	Quality      int
	MaxEdge      int
	ConvertWebP  bool
	AnimatedWebM bool
	VideoMaxEdge int
	VideoCRF     int
	FFmpegPath   string
	SkipIfLarger bool
}

// Result is the processed file content.
type Result struct {
	Data     []byte
	Ext      string
	Width    int
	Height   int
	Animated bool
	Note     string
}

var imageExts = map[string]bool{
	".png": true, ".jpg": true, ".jpeg": true, ".gif": true, ".webp": true,
	".bmp": true, ".tif": true, ".tiff": true, ".apng": true,
}

// IsImage reports whether a path looks like a supported raster image.
func IsImage(path string) bool {
	return imageExts[strings.ToLower(filepath.Ext(path))]
}

// Convert compresses a static image to WebP and turns animated images into WebM.
func Convert(path string, opts Options) (Result, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return Result{}, err
	}
	ext := strings.ToLower(strings.TrimPrefix(filepath.Ext(path), "."))
	if ext == "jpeg" {
		ext = "jpg"
	}
	if !imageExts["."+ext] {
		return Result{}, fmt.Errorf("不支持的文件类型 .%s", ext)
	}

	animated := isAnimated(data, ext)
	if animated {
		if !opts.AnimatedWebM {
			return Result{Data: data, Ext: ext, Animated: true, Note: "保留原动图"}, nil
		}
		out, err := convertVideo(path, opts)
		if err != nil {
			return Result{}, err
		}
		return Result{Data: out, Ext: "webm", Animated: true, Note: "动图已转换为 WebM"}, nil
	}

	img, err := decodeStatic(data, path, ext)
	if err != nil {
		return Result{}, fmt.Errorf("解码失败: %w", err)
	}
	if opts.MaxEdge > 0 {
		b := img.Bounds()
		if max(b.Dx(), b.Dy()) > opts.MaxEdge {
			img = imaging.Fit(img, opts.MaxEdge, opts.MaxEdge, imaging.Lanczos)
		}
	}

	out, outExt, err := encodeStatic(img, ext, opts)
	if err != nil {
		return Result{}, err
	}
	note := ""
	if outExt == "webp" {
		note = fmt.Sprintf("已压缩为 WebP")
	} else {
		note = "已压缩为 " + strings.ToUpper(outExt)
	}
	if opts.SkipIfLarger && len(out) >= len(data) {
		out, outExt = data, ext
		note = "压缩后更大，已保留原图"
	}
	b := img.Bounds()
	return Result{Data: out, Ext: outExt, Width: b.Dx(), Height: b.Dy(), Note: note}, nil
}

func decodeStatic(data []byte, path, ext string) (image.Image, error) {
	if ext == "webp" {
		return webp.Decode(bytes.NewReader(data), webp.Options{AutoRotate: true})
	}
	return imaging.Open(path, imaging.AutoOrientation(true))
}

func encodeStatic(img image.Image, ext string, opts Options) ([]byte, string, error) {
	var buf bytes.Buffer
	if opts.ConvertWebP {
		if err := webp.Encode(&buf, img, webp.Options{Quality: opts.Quality, Method: 4}); err != nil {
			return nil, "", fmt.Errorf("WebP 编码失败: %w", err)
		}
		return buf.Bytes(), "webp", nil
	}
	switch ext {
	case "jpg":
		q := opts.Quality
		if q <= 0 {
			q = 82
		}
		if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: q}); err != nil {
			return nil, "", err
		}
		return buf.Bytes(), "jpg", nil
	case "png":
		enc := png.Encoder{CompressionLevel: png.BestCompression}
		if err := enc.Encode(&buf, img); err != nil {
			return nil, "", err
		}
		return buf.Bytes(), "png", nil
	default:
		if err := webp.Encode(&buf, img, webp.Options{Quality: opts.Quality, Method: 4}); err != nil {
			return nil, "", err
		}
		return buf.Bytes(), "webp", nil
	}
}

func isAnimated(data []byte, ext string) bool {
	switch ext {
	case "gif":
		g, err := gif.DecodeAll(bytes.NewReader(data))
		return err == nil && len(g.Image) > 1
	case "webp":
		return isAnimatedWebP(data)
	case "png", "apng":
		return isAPNG(data)
	default:
		return false
	}
}

func isAPNG(data []byte) bool {
	if len(data) < 8 || !bytes.Equal(data[:8], []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n'}) {
		return false
	}
	for i := 8; i+8 <= len(data); {
		length := int(binary.BigEndian.Uint32(data[i:]))
		typ := string(data[i+4 : i+8])
		if typ == "acTL" {
			return true
		}
		if typ == "IDAT" || typ == "IEND" {
			return false
		}
		next := i + 12 + length
		if length < 0 || next <= i || next > len(data) {
			return false
		}
		i = next
	}
	return false
}

func isAnimatedWebP(data []byte) bool {
	if len(data) < 12 || string(data[:4]) != "RIFF" || string(data[8:12]) != "WEBP" {
		return false
	}
	for i := 12; i+8 <= len(data); {
		id := string(data[i : i+4])
		size := int(binary.LittleEndian.Uint32(data[i+4 : i+8]))
		if id == "ANMF" {
			return true
		}
		next := i + 8 + size
		if size < 0 || next <= i || next > len(data) {
			return false
		}
		if next%2 == 1 {
			next++
		}
		i = next
	}
	return false
}

func findFFmpeg(opts Options) (string, error) {
	if p := strings.TrimSpace(opts.FFmpegPath); p != "" {
		if st, err := os.Stat(p); err == nil && !st.IsDir() {
			return p, nil
		}
		if found, err := exec.LookPath(p); err == nil {
			return found, nil
		}
		return "", fmt.Errorf("找不到 ffmpeg: %s", p)
	}
	found, err := exec.LookPath("ffmpeg")
	if err != nil {
		return "", errors.New("未找到 ffmpeg，请安装 ffmpeg 或在设置中填写 ffmpeg 路径")
	}
	return found, nil
}

func convertVideo(input string, opts Options) ([]byte, error) {
	ff, err := findFFmpeg(opts)
	if err != nil {
		return nil, err
	}
	dir, err := os.MkdirTemp("", "bettergitpic-*")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)
	outPath := filepath.Join(dir, "out.webm")

	crf := opts.VideoCRF
	if crf <= 0 {
		crf = 32
	}
	scale := "scale=trunc(iw/2)*2:trunc(ih/2)*2"
	if opts.VideoMaxEdge > 0 {
		scale = fmt.Sprintf("scale=min(%d\\,iw):-2", opts.VideoMaxEdge)
	}
	baseArgs := []string{
		"-y", "-v", "error", "-i", input, "-an",
		"-vf", scale, "-pix_fmt", "yuv420p",
		"-b:v", "0", "-crf", fmt.Sprint(crf),
		"-row-mt", "1", "-deadline", "good", "-cpu-used", "2",
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()

	for _, codec := range []string{"libvpx-vp9", "libvpx"} {
		args := append(append([]string{}, baseArgs...), "-c:v", codec, outPath)
		cmd := exec.CommandContext(ctx, ff, args...)
		cmd.SysProcAttr = sysProcAttr()
		if output, err := cmd.CombinedOutput(); err == nil {
			return os.ReadFile(outPath)
		} else if codec == "libvpx-vp9" {
			continue
		} else {
			return nil, fmt.Errorf("ffmpeg 转换失败: %s", strings.TrimSpace(string(output)))
		}
	}
	return nil, errors.New("ffmpeg 转换失败")
}
