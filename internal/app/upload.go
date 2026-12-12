package app

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/OShinTeam/BetterGitPic/internal/config"
	"github.com/OShinTeam/BetterGitPic/internal/namer"
	"github.com/egoist/mygo/ui"
	"github.com/oneo-me/onevra/source/components"
	"github.com/oneo-me/onevra/source/icons/lucide"
	"github.com/oneo-me/onevra/source/shells/sidebar"
)

func (a *App) uploadPage(c *ui.Context) {
	t := c.Theme()
	ui.Column(c).Fill().Gap(t.Space(2.5)).
		Padding(sidebar.HeaderHeight(c)+t.Space(3), t.Space(4), t.Space(3), t.Space(4)).
		Children(func() {
			a.dropZone(c)
			a.queueSection(c)
			ui.Divider(c)
			a.actionBar(c)
		})
}

func (a *App) dropZone(c *ui.Context) {
	t := c.Theme()
	zone := ui.Column(c).FillWidth().Height(196).Padding(t.Space(4)).Gap(t.Space(1.25)).
		Radius(t.Radius*2).Background(t.Text.Alpha(0.03)).Border(1, t.Border).
		AlignItems(ui.Center).Justify(ui.Center)
	over := zone.FileDragOver()
	dropped := zone.DroppedFiles()
	if over {
		zone.Border(1, t.Accent).Background(t.Accent.Alpha(0.06))
	}
	if len(dropped) > 0 {
		if n := a.addPaths(dropped); n == 0 {
			c.Toast("没有可处理的图片")
		} else {
			c.Toast(fmt.Sprintf("已加入 %d 个文件，正在压缩", n))
		}
		c.Invalidate()
	}
	zone.Children(func() {
		ui.Box(c).Width(44).Height(44).Radius(t.Radius * 2).Background(t.Accent.Alpha(0.10)).
			AlignItems(ui.Center).Justify(ui.Center).Children(func() {
			components.Icon(c, lucide.Upload).Size(20, 20).TextColor(t.Accent)
		})
		components.Text(c, "拖拽图片到这里").FontSize(17).Bold()
		components.Text(c, "支持 PNG / JPEG / GIF / WebP / BMP / TIFF / APNG").
			FontSize(11).TextColor(t.TextMuted)
		ui.Row(c).Gap(t.Space(2)).Padding(t.Space(1.5), 0, 0, 0).Children(func() {
			if components.Button(c, "选择文件", components.ButtonPrimary).Clicked() {
				a.pickFiles()
			}
			if components.Button(c, "压缩设置", components.ButtonGhost).Clicked() {
				a.page = "settings"
				a.form = newSettingsForm(a.cfg)
			}
		})
	})
}

func (a *App) queueSection(c *ui.Context) {
	t := c.Theme()
	ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(t.Space(1.5)).
		Padding(0, t.Space(0.5), 0, t.Space(0.5)).Children(func() {
		components.Text(c, "上传队列").FontSize(14).Bold()
		components.Text(c, strconv.Itoa(len(a.items))).FontSize(13).TextColor(t.TextMuted)
		ui.Spacer(c)
		if len(a.items) > 0 {
			if components.Button(c, "清空", components.ButtonGhost).Disabled(a.busy).Clicked() {
				a.items = nil
				a.payloads = map[string][]byte{}
				a.thumbs = map[string]*ui.Bitmap{}
				a.status = "队列已清空"
			}
		}
	})
	a.queueBody(c)
}

func (a *App) queueBody(c *ui.Context) {
	t := c.Theme()
	ui.Box(c).FillWidth().Grow(1).MinHeight(0).Children(func() {
		if len(a.items) == 0 {
			ui.Column(c).Fill().AlignItems(ui.Center).Justify(ui.Center).Gap(t.Space(1.5)).Children(func() {
				components.Icon(c, lucide.Inbox).Size(22, 22).TextColor(t.TextMuted)
				components.Text(c, "队列是空的").FontSize(13).Bold().TextColor(t.TextMuted)
				components.Text(c, "拖入图片，或点击上方「选择文件」").FontSize(11).TextColor(t.TextMuted)
				components.Text(c, "上传目标："+repoLine(a.cfg)).FontSize(10).TextColor(t.TextMuted)
			})
			return
		}
		ui.Column(c).Fill().Gap(t.Space(0.5)).Children(func() {
			components.List(c, &a.list, len(a.items), func(i int) {
				a.uploadRow(c, a.items[i])
			}).FillWidth().Grow(1)
			// Removing an item mid-list would break the indices of the rows
			// rendered after it, so apply the removal once the list is done.
			a.applyPendingRemove()
		})
	})
}

func (a *App) uploadRow(c *ui.Context, it *UploadItem) {
	t := c.Theme()
	ui.Row(c).FillWidth().Padding(t.Space(1.25), t.Space(0.5)).Gap(t.Space(2)).
		AlignItems(ui.Center).Children(func() {
		box := ui.Box(c).Width(40).Height(40).Radius(t.Radius).Clip().
			Background(t.Text.Alpha(0.04)).AlignItems(ui.Center).Justify(ui.Center)
		box.Children(func() {
			if bmp := a.thumbs[it.ID]; bmp != nil {
				components.Image(c, bmp).Fit(ui.Cover).Width(40).Height(40)
				return
			}
			components.Text(c, uploadFormat(it.Ext)).FontSize(9).TextColor(t.TextMuted)
		})
		ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
			ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(t.Space(2)).Children(func() {
				components.TextBox(c, &it.CustomName, components.TextBoxOptions{}).
					Placeholder(it.Name).Width(260).Shrink(0).
					Disabled(it.Status == statusUploading || it.Status == statusDone)
				if name := namePreview(a.cfg, it); name != "" {
					components.Text(c, name).FontSize(11).TextColor(t.TextMuted).SingleLine().Ellipsis("…")
				}
			})
			ui.Row(c).Gap(t.Space(1.5)).AlignItems(ui.Center).Children(func() {
				if it.Ext != "" {
					components.Badge(c, strings.ToUpper(it.Ext), components.BadgeOptions{Tone: extTone(it.Ext)})
				}
				components.Text(c, sizeLine(it)).FontSize(11).TextColor(t.TextMuted)
				components.Text(c, statusLabel(it)).FontSize(11).TextColor(statusColor(c, it))
				if it.Message != "" {
					components.Text(c, it.Message).FontSize(10).TextColor(t.TextMuted).MaxWidth(320).SingleLine()
				}
			})
		})
		if it.Status == statusDone && it.URL != "" {
			if components.Button(c, "MD", components.ButtonGhost).Clicked() {
				a.copyText(c, markdownFor(it.Name, it.URL), "Markdown")
			}
			if components.Button(c, "BB", components.ButtonGhost).Clicked() {
				a.copyText(c, bbcodeFor(it.URL), "BBCode")
			}
			if components.Button(c, "链接", components.ButtonGhost).Clicked() {
				a.copyText(c, it.URL, "链接")
			}
		}
		if it.Status != statusUploading && !a.busy {
			if components.Button(c, "移除", components.ButtonGhost).Clicked() {
				a.pendingRemove = it.ID
			}
		}
	})
	ui.Divider(c)
}

func (a *App) applyPendingRemove() {
	if a.pendingRemove == "" {
		return
	}
	id := a.pendingRemove
	a.pendingRemove = ""
	next := a.items[:0]
	for _, item := range a.items {
		if item.ID != id {
			next = append(next, item)
		}
	}
	a.items = next
	delete(a.payloads, id)
	delete(a.thumbs, id)
}

func (a *App) actionBar(c *ui.Context) {
	t := c.Theme()
	ready, done, failed := counts(a.items)
	ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(t.Space(2)).Children(func() {
		ui.Column(c).Grow(1).Gap(2).Children(func() {
			components.Text(c, fmt.Sprintf("就绪 %d · 已上传 %d · 失败 %d", ready, done, failed)).
				FontSize(11).Bold()
			if a.busy {
				components.Progress(c, a.progress).FillWidth()
			}
			components.Text(c, a.status).FontSize(11).TextColor(t.TextMuted).SingleLine()
		})
		if done > 0 && ready == 0 {
			if components.Button(c, "复制全部 Markdown", components.ButtonSecondary).Clicked() {
				var lines []string
				for _, it := range a.items {
					if it.Status == statusDone && it.URL != "" {
						lines = append(lines, markdownFor(it.Name, it.URL))
					}
				}
				a.copyText(c, strings.Join(lines, "\n"), "全部 Markdown")
			}
		}
		if components.Button(c, "开始上传", components.ButtonPrimary).Disabled(a.busy || ready == 0).Clicked() {
			a.startUpload(c)
		}
	})
}

func counts(items []*UploadItem) (ready, done, failed int) {
	for _, it := range items {
		switch it.Status {
		case statusReady:
			ready++
		case statusDone:
			done++
		case statusError:
			failed++
		}
	}
	return
}

func sizeLine(it *UploadItem) string {
	if it.OutSize > 0 {
		return humanSize(it.InSize) + " → " + humanSize(int64(it.OutSize))
	}
	return humanSize(it.InSize)
}

func namePreview(cfg config.Config, it *UploadItem) string {
	switch it.Status {
	case statusReady:
		name, err := namer.Build(cfg.NameTemplate, it.Stem(), it.Ext, it.Hash, time.Now())
		if err != nil {
			return ""
		}
		return "→ " + namer.Join(cfg.Path, name)
	case statusDone:
		if it.RepoPath != "" {
			return "→ " + it.RepoPath
		}
	}
	return ""
}

func uploadFormat(ext string) string {
	if ext == "" {
		return "…"
	}
	return strings.ToUpper(ext)
}

func statusLabel(it *UploadItem) string {
	switch it.Status {
	case statusProcessing:
		return "压缩中"
	case statusReady:
		return "就绪"
	case statusUploading:
		return "上传中"
	case statusDone:
		return "已上传"
	case statusError:
		return "失败"
	}
	return it.Status
}

func statusColor(c *ui.Context, it *UploadItem) ui.Color {
	t := c.Theme()
	switch it.Status {
	case statusReady:
		return t.Success
	case statusDone:
		return t.Accent
	case statusError:
		return t.Danger
	case statusUploading:
		return t.Warning
	}
	return t.TextMuted
}

func extTone(ext string) components.BadgeTone {
	switch strings.ToLower(ext) {
	case "webm":
		return components.BadgeAccent
	case "webp":
		return components.BadgeSuccess
	default:
		return components.BadgeNeutral
	}
}
