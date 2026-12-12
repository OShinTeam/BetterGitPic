package namer

import (
	"fmt"
	"path"
	"regexp"
	"strings"
	"time"
)

// Presets maps a human-readable naming mode to a template.
var Presets = []struct {
	Key, Label, Template string
}{
	{"hash", "12 位哈希", "{hash12}.{ext}"},
	{"hash-date", "哈希 + 日期文件夹", "{year}/{month}/{day}/{hash12}.{ext}"},
	{"name", "原文件名", "{name}.{ext}"},
	{"name-hash", "原文件名 + 哈希", "{name}-{hash12}.{ext}"},
	{"date-name", "日期文件夹 + 原文件名", "{year}-{month}-{day}/{name}.{ext}"},
	{"custom", "自定义", ""},
}

// TemplateForPreset returns the template for a preset key.
func TemplateForPreset(key string) string {
	for _, p := range Presets {
		if p.Key == key {
			return p.Template
		}
	}
	return ""
}

// PresetForTemplate returns the preset key matching a template, or "custom".
func PresetForTemplate(tpl string) string {
	for _, p := range Presets {
		if p.Key != "custom" && p.Template == tpl {
			return p.Key
		}
	}
	return "custom"
}

var unsafe = regexp.MustCompile(`[\\:*?"<>|\x00-\x1f]`)

// Sanitize keeps names safe for git paths on every platform.
func Sanitize(name string) string {
	name = unsafe.ReplaceAllString(name, "-")
	name = strings.TrimSpace(name)
	name = strings.Trim(name, " .")
	if name == "" {
		name = "image"
	}
	return name
}

// Build renders a naming template into a repository-relative path.
// Supported tokens: {name} {hash} {hash12} {ext} {year} {month} {day}
// {timestamp}. A missing extension is appended when the template omits {ext}.
func Build(template, originalName, ext, hash string, now time.Time) (string, error) {
	base := strings.TrimSuffix(originalName, path.Ext(originalName))
	tpl := strings.TrimSpace(template)
	if tpl == "" {
		tpl = "{hash12}.{ext}"
	}
	ext = strings.TrimPrefix(strings.ToLower(ext), ".")
	replacer := strings.NewReplacer(
		"{name}", Sanitize(base),
		"{hash12}", hash,
		"{hash}", hash,
		"{ext}", ext,
		"{year}", now.Format("2006"),
		"{month}", now.Format("01"),
		"{day}", now.Format("02"),
		"{timestamp}", fmt.Sprintf("%d", now.Unix()),
	)
	out := replacer.Replace(tpl)
	out = strings.ReplaceAll(out, "\\", "/")
	out = strings.ReplaceAll(out, "//", "/")
	if strings.HasSuffix(out, "/") || out == "" {
		return "", fmt.Errorf("命名模板没有生成文件名")
	}
	if !strings.Contains(tpl, "{ext}") {
		out += "." + ext
	}
	cleaned := path.Clean(out)
	if cleaned == "." || strings.HasPrefix(cleaned, "../") || strings.HasPrefix(cleaned, "/") {
		return "", fmt.Errorf("命名模板生成了非法路径")
	}
	return cleaned, nil
}

// Join joins a repository prefix and a relative path.
func Join(prefix, name string) string {
	prefix = strings.Trim(strings.ReplaceAll(prefix, "\\", "/"), "/")
	name = strings.Trim(strings.ReplaceAll(name, "\\", "/"), "/")
	if prefix == "" {
		return name
	}
	return path.Clean(prefix + "/" + name)
}
