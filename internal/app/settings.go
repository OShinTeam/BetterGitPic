package app

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/OShinTeam/BetterGitPic/internal/config"
	"github.com/OShinTeam/BetterGitPic/internal/gitrepo"
	"github.com/OShinTeam/BetterGitPic/internal/namer"
	"github.com/egoist/mygo/ui"
	"github.com/oneo-me/onevra/source/components"
	"github.com/oneo-me/onevra/source/shells/sidebar"
)

type settingsForm struct {
	owner, repo, branch, path, token, remote, username string
	method                                             string
	rawTemplate, proxyPrefix, httpProxy                string
	preset, template                                   string
	quality                                            float64
	maxEdge, videoMaxEdge, videoCRF, ffmpeg            string
	convert, animated, skipLarger                      bool
	commit                                             string
}

func newSettingsForm(cfg config.Config) settingsForm {
	return settingsForm{
		owner:        cfg.Owner,
		repo:         cfg.Repo,
		branch:       cfg.Branch,
		path:         cfg.Path,
		token:        cfg.Token,
		remote:       cfg.RemoteURL,
		username:     cfg.Username,
		method:       cfg.Method,
		rawTemplate:  cfg.RawTemplate,
		proxyPrefix:  cfg.ProxyPrefix,
		httpProxy:    cfg.HTTPProxy,
		preset:       namer.PresetForTemplate(cfg.NameTemplate),
		template:     cfg.NameTemplate,
		quality:      float64(cfg.Quality),
		maxEdge:      strconv.Itoa(cfg.MaxEdge),
		videoMaxEdge: strconv.Itoa(cfg.VideoMaxEdge),
		videoCRF:     strconv.Itoa(cfg.VideoCRF),
		ffmpeg:       cfg.FFmpegPath,
		convert:      cfg.ConvertWebP,
		animated:     cfg.AnimatedWebM,
		skipLarger:   cfg.SkipIfLarger,
		commit:       cfg.CommitMessage,
	}
}

func (f settingsForm) build(base config.Config) config.Config {
	cfg := base
	cfg.Owner = strings.TrimSpace(f.owner)
	cfg.Repo = strings.TrimSpace(f.repo)
	cfg.Branch = strings.TrimSpace(f.branch)
	cfg.Path = strings.TrimSpace(f.path)
	cfg.Token = strings.TrimSpace(f.token)
	cfg.RemoteURL = strings.TrimSpace(f.remote)
	cfg.Username = strings.TrimSpace(f.username)
	cfg.Method = f.method
	cfg.RawTemplate = strings.TrimSpace(f.rawTemplate)
	cfg.ProxyPrefix = strings.TrimSpace(f.proxyPrefix)
	cfg.HTTPProxy = strings.TrimSpace(f.httpProxy)
	cfg.NameTemplate = strings.TrimSpace(f.template)
	cfg.NamePreset = f.preset
	cfg.Quality = clampInt(int(f.quality+0.5), 1, 100)
	cfg.MaxEdge = clampInt(atoiDefault(f.maxEdge, cfg.MaxEdge), 0, 20000)
	cfg.VideoMaxEdge = clampInt(atoiDefault(f.videoMaxEdge, cfg.VideoMaxEdge), 0, 4000)
	cfg.VideoCRF = clampInt(atoiDefault(f.videoCRF, cfg.VideoCRF), 4, 63)
	cfg.FFmpegPath = strings.TrimSpace(f.ffmpeg)
	cfg.ConvertWebP = f.convert
	cfg.AnimatedWebM = f.animated
	cfg.SkipIfLarger = f.skipLarger
	cfg.CommitMessage = f.commit
	return cfg
}

func (a *App) settingsPage(c *ui.Context) {
	t := c.Theme()
	dirty := a.form != newSettingsForm(a.cfg)
	ui.Column(c).Fill().MinHeight(0).Padding(sidebar.HeaderHeight(c), 0, 0, 0).Children(func() {
		ui.Scroll(c).FillWidth().Grow(1).TrackScroll(&a.settingsScroll).Children(func() {
			ui.Column(c).FillWidth().
				Padding(t.Space(4), t.Space(6), t.Space(4), t.Space(6)).
				Gap(t.Space(5)).Children(func() {
				a.repoSection(c)
				a.linkSection(c)
				a.namingSection(c)
				a.imageSection(c)
			})
		})
		ui.Divider(c)
		a.settingsFooter(c, dirty)
	})
}

func (a *App) settingsFooter(c *ui.Context, dirty bool) {
	t := c.Theme()
	ui.Row(c).FillWidth().Shrink(0).AlignItems(ui.Center).Gap(t.Space(2)).
		Padding(t.Space(2.5), t.Space(6)).Children(func() {
		if dirty {
			components.Text(c, "有未保存的更改").FontSize(12).TextColor(t.Warning).Grow(1)
		} else {
			components.Text(c, "").Grow(1)
		}
		if components.Button(c, "测试连接", components.ButtonGhost).Clicked() {
			a.testConnection()
			c.Toast("正在测试连接…")
		}
		if components.Button(c, "恢复默认", components.ButtonGhost).Clicked() {
			a.form = newSettingsForm(config.Default())
			c.Toast("已恢复默认值，保存后生效")
		}
		if components.Button(c, "保存", components.ButtonPrimary).Disabled(!dirty).Clicked() {
			a.saveSettings(c)
		}
	})
}

func settingsSection(c *ui.Context, title string, rows func()) {
	t := c.Theme()
	ui.Column(c).FillWidth().Gap(t.Space(3)).Children(func() {
		components.Text(c, title).FontSize(t.Rem(.78)).Bold().TextColor(t.TextMuted)
		ui.Column(c).FillWidth().Gap(t.Space(3)).Children(rows)
	})
}

func settingRow(c *ui.Context, title, desc string, control func()) {
	t := c.Theme()
	ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(t.Space(4)).Children(func() {
		ui.Column(c).Width(t.Space(48)).Shrink(0).Gap(t.Space(0.5)).Children(func() {
			components.Text(c, title).SingleLine().Ellipsis("…")
			if desc != "" {
				components.Text(c, desc).FontSize(t.Rem(0.72)).TextColor(t.TextMuted).Wrap()
			}
		})
		ui.Column(c).Grow(1).MinWidth(0).Children(func() {
			if control != nil {
				control()
			}
		})
	})
}

func (a *App) repoSection(c *ui.Context) {
	settingsSection(c, "仓库", func() {
		settingRow(c, "仓库地址", "GitHub 仓库可留空", func() {
			textControl(c, &a.form.remote, "https://gitlab.com/user/repo.git", false, 0)
		})
		settingRow(c, "分支", "", func() {
			textControl(c, &a.form.branch, "main", false, 160)
		})
		settingRow(c, "目录", "仓库内的图片目录，留空为根目录", func() {
			textControl(c, &a.form.path, "images", false, 260)
		})
		settingRow(c, "上传方式", "", func() { a.methodPicker(c) })
		if a.form.method == config.MethodGit {
			settingRow(c, "认证", "使用本机 git 凭证，不读取 Token", nil)
		} else {
			settingRow(c, "Owner", "", func() {
				textControl(c, &a.form.owner, "octocat", false, 260)
			})
			settingRow(c, "Repo", "", func() {
				textControl(c, &a.form.repo, "images", false, 260)
			})
			settingRow(c, "Token", "仅保存在本机", func() {
				textControl(c, &a.form.token, "ghp_…", true, 0)
			})
		}
		settingRow(c, "Commit 信息", "{count} 会替换为文件数", func() {
			textControl(c, &a.form.commit, "chore: upload {count} image(s)", false, 0)
		})
	})
}

func (a *App) linkSection(c *ui.Context) {
	settingsSection(c, "链接与代理", func() {
		settingRow(c, "反向代理前缀", "直接拼在图片直链前；GitHub 仓库的图库预览也走这里", func() {
			textControl(c, &a.form.proxyPrefix, "https://ghproxy.net/", false, 0)
		})
		settingRow(c, "HTTP 代理", "上传和读取仓库时使用", func() {
			textControl(c, &a.form.httpProxy, "http://127.0.0.1:7890", false, 0)
		})
		settingRow(c, "Raw URL 模板", "自定义域名时填写，支持 {owner} {repo} {branch} {path}", func() {
			textControl(c, &a.form.rawTemplate, "https://raw.githubusercontent.com/{owner}/{repo}/{branch}/{path}", false, 0)
		})
	})
}

func (a *App) namingSection(c *ui.Context) {
	settingsSection(c, "自动重命名", func() {
		settingRow(c, "命名预设", "", func() { a.presetPicker(c) })
		settingRow(c, "命名模板", "支持 {name} {hash12} {ext} {year} {month} {day} {timestamp}", func() {
			textControl(c, &a.form.template, "{hash12}.{ext}", false, 0)
		})
		settingRow(c, "输出预览", "", func() {
			components.Text(c, a.namingPreview()).FontSize(12).TextColor(c.Theme().TextMuted).
				MaxWidth(460).SingleLine().Ellipsis("…")
		})
	})
}

func (a *App) imageSection(c *ui.Context) {
	t := c.Theme()
	settingsSection(c, "图片处理", func() {
		settingRow(c, "WebP 质量", "1-100，越高越清晰、体积越大", func() {
			ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(t.Space(2)).Children(func() {
				components.Slider(c, &a.form.quality, 1, 100, components.SliderOptions{Step: 1}).
					Label("WebP 质量").Grow(1)
				components.Text(c, fmt.Sprintf("%.0f", a.form.quality)).FontSize(12).Width(28)
			})
		})
		settingRow(c, "最长边 (px)", "0 表示不缩放", func() {
			textControl(c, &a.form.maxEdge, "1920", false, 160)
		})
		settingRow(c, "转换为 WebP", "", func() { toggle(c, &a.form.convert, "转换为 WebP") })
		settingRow(c, "压缩后更大时保留原图", "", func() { toggle(c, &a.form.skipLarger, "保留原图") })
		settingRow(c, "动图转换为 WebM", "", func() { toggle(c, &a.form.animated, "动图转换为 WebM") })
		settingRow(c, "WebM 最长边 (px)", "0 表示原始尺寸", func() {
			textControl(c, &a.form.videoMaxEdge, "800", false, 160)
		})
		settingRow(c, "WebM CRF", "4-63，越大体积越小", func() {
			textControl(c, &a.form.videoCRF, "32", false, 160)
		})
		settingRow(c, "ffmpeg 路径", "留空则从 PATH 查找", func() {
			textControl(c, &a.form.ffmpeg, "ffmpeg", false, 0)
		})
	})
}

func textControl(c *ui.Context, value *string, placeholder string, password bool, width float32) {
	box := components.TextBox(c, value, components.TextBoxOptions{}).Placeholder(placeholder)
	if width > 0 {
		box.Width(width).Shrink(0)
	} else {
		box.FillWidth()
	}
	if password {
		box.Password()
	}
}

func toggle(c *ui.Context, value *bool, label string) {
	components.Switch(c, value, label, components.SwitchOptions{HideLabel: true})
}

func (a *App) methodPicker(c *ui.Context) {
	sel := components.Select(c, &a.form.method)
	sel.Trigger.Label("上传方式").Width(260).Shrink(0).Children(func() {
		components.Text(c, methodChoiceLabel(a.form.method)).SingleLine()
	})
	sel.Popup(func(panel ui.Element) {
		for _, opt := range methodChoices() {
			item := sel.Item(opt.value)
			item.Children(func() { components.Text(c, opt.label) })
		}
	})
	if sel.Trigger.Changed() {
		c.Invalidate()
	}
}

func methodChoices() []struct{ value, label string } {
	return []struct{ value, label string }{
		{config.MethodGitHub, "GitHub API（快速批量）"},
		{config.MethodGit, "Git CLI（任意仓库）"},
	}
}

func methodChoiceLabel(value string) string {
	for _, c := range methodChoices() {
		if c.value == value {
			return c.label
		}
	}
	return value
}

func (a *App) presetPicker(c *ui.Context) {
	sel := components.Select(c, &a.form.preset)
	sel.Trigger.Label("命名预设").Width(260).Shrink(0).Children(func() {
		components.Text(c, presetOptionLabel(a.form.preset)).SingleLine()
	})
	sel.Popup(func(panel ui.Element) {
		for _, p := range namer.Presets {
			item := sel.Item(p.Key)
			item.Children(func() { components.Text(c, p.Label) })
		}
	})
	if sel.Trigger.Changed() {
		if tpl := namer.TemplateForPreset(a.form.preset); tpl != "" {
			a.form.template = tpl
		}
		c.Invalidate()
	}
}

func presetOptionLabel(key string) string {
	for _, p := range namer.Presets {
		if p.Key == key {
			return p.Label
		}
	}
	return "自定义"
}

func (a *App) namingPreview() string {
	p, err := namer.Build(a.form.template, "example-photo.png", "webp", "a1b2c3d4e5f6", time.Now())
	if err != nil {
		return "模板错误: " + err.Error()
	}
	return "示例: " + namer.Join(a.form.path, p)
}

func (a *App) testConnection() {
	cfg := a.form.build(a.cfg)
	if cfg.Owner == "" && cfg.RemoteURL == "" {
		a.notify("请先填写仓库地址或 Owner/Repo")
		return
	}
	go func() {
		err := gitrepo.New(settingsFrom(cfg)).Test(context.Background())
		if err != nil {
			a.notify("连接失败: " + err.Error())
			return
		}
		a.notify("连接成功")
	}()
}

func (a *App) saveSettings(c *ui.Context) {
	cfg := a.form.build(a.cfg)
	if err := config.Save(cfg); err != nil {
		c.Toast("保存失败: " + err.Error())
		return
	}
	if saved, err := config.Load(); err == nil {
		cfg = saved
	}
	a.cfg = cfg
	a.form = newSettingsForm(cfg)
	a.galleryLoaded = false
	c.Toast("设置已保存")
}

func atoiDefault(s string, def int) int {
	v, err := strconv.Atoi(strings.TrimSpace(s))
	if err != nil {
		return def
	}
	return v
}

func clampInt(v, lo, hi int) int {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}
