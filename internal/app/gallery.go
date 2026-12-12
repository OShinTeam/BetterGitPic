package app

import (
	"context"
	"path/filepath"
	"strconv"
	"strings"
	"sync"

	"github.com/OShinTeam/BetterGitPic/internal/config"
	"github.com/OShinTeam/BetterGitPic/internal/gitrepo"
	"github.com/egoist/mygo/ui"
	"github.com/oneo-me/onevra/source/components"
	"github.com/oneo-me/onevra/source/icons/lucide"
	"github.com/oneo-me/onevra/source/shells/sidebar"
)

const galleryLimit = 300

func (a *App) galleryPage(c *ui.Context) {
	t := c.Theme()
	ui.Column(c).Fill().Gap(t.Space(2.5)).
		Padding(sidebar.HeaderHeight(c)+t.Space(3), t.Space(4), t.Space(3), t.Space(4)).
		Children(func() {
			ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(t.Space(2)).Children(func() {
				components.Text(c, repoLine(a.cfg)).FontSize(12).TextColor(t.TextMuted)
				ui.Spacer(c)
				components.TextBox(c, &a.query, components.TextBoxOptions{LeadingIcon: lucide.Search()}).
					Placeholder("搜索文件名…").Width(240)
				if components.Button(c, "刷新", components.ButtonSecondary).Disabled(a.galleryLoading).Clicked() {
					a.refreshGallery()
					c.Invalidate()
				}
				if a.galleryLoading {
					components.Spinner(c, components.SpinnerSpokes)
				}
			})
			if a.galleryError != "" {
				components.Text(c, a.galleryError).FontSize(12).TextColor(t.Danger).Wrap()
			}
			a.galleryBody(c)
		})
}

func (a *App) galleryBody(c *ui.Context) {
	t := c.Theme()
	a.visible = a.filtered()
	if a.selected >= len(a.visible) {
		a.selected = -1
	}
	ui.Box(c).FillWidth().Grow(1).MinHeight(0).Children(func() {
		switch {
		case a.galleryLoading && len(a.gallery) == 0:
			ui.Column(c).Fill().Gap(t.Space(2)).AlignItems(ui.Center).Justify(ui.Center).Children(func() {
				components.Spinner(c, components.SpinnerSpokes)
				components.Text(c, "正在读取仓库文件…").FontSize(12).TextColor(t.TextMuted)
			})
		case len(a.visible) == 0:
			ui.Column(c).Fill().Gap(t.Space(2)).AlignItems(ui.Center).Justify(ui.Center).Children(func() {
				components.Icon(c, lucide.Image).Size(30, 30).TextColor(t.TextMuted)
				components.Text(c, emptyTitle(a)).FontSize(14).Bold()
				components.Text(c, emptyHint(a)).FontSize(12).TextColor(t.TextMuted)
				if components.Button(c, "读取仓库", components.ButtonSecondary).Clicked() {
					a.refreshGallery()
					c.Invalidate()
				}
			})
		default:
			ui.Column(c).Fill().Gap(t.Space(2)).Children(func() {
				ui.Scroll(c).FillWidth().Grow(1).TrackScroll(&a.galleryScroll).Children(func() {
					ui.Column(c).FillWidth().Gap(t.Space(4)).
						Padding(0, t.Space(0.5), t.Space(2), t.Space(0.5)).Children(func() {
						for _, group := range groupByFolder(a.visible) {
							a.galleryFolder(c, group)
						}
					})
				})
				components.Text(c, galleryFooter(a)).FontSize(11).TextColor(t.TextMuted)
			})
		}
	})
}

type folderGroup struct {
	Path  string
	Files []RepoFile
}

// groupByFolder keeps the sorted order and groups files by their directory.
func groupByFolder(files []RepoFile) []folderGroup {
	index := make(map[string]int, 8)
	groups := make([]folderGroup, 0, 8)
	for _, f := range files {
		dir := filepath.ToSlash(filepath.Dir(f.Path))
		if dir == "." {
			dir = ""
		}
		i, ok := index[dir]
		if !ok {
			i = len(groups)
			index[dir] = i
			groups = append(groups, folderGroup{Path: dir})
		}
		groups[i].Files = append(groups[i].Files, f)
	}
	return groups
}

func folderLabel(dir string) string {
	if dir == "" {
		return "根目录"
	}
	return dir
}

func (a *App) galleryFolder(c *ui.Context, group folderGroup) {
	t := c.Theme()
	ui.Column(c).FillWidth().Gap(t.Space(2)).Children(func() {
		ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(t.Space(1.5)).Children(func() {
			components.Icon(c, lucide.Folder).Size(14, 14).TextColor(t.TextMuted)
			components.Text(c, folderLabel(group.Path)).FontSize(13).SingleLine().Ellipsis("…")
			components.Text(c, strconv.Itoa(len(group.Files))).FontSize(11).TextColor(t.TextMuted)
		})
		ui.Row(c).FillWidth().Wrap().Gap(t.Space(1.5)).Children(func() {
			for _, f := range group.Files {
				a.galleryCell(c, f)
			}
		})
	})
}

func (a *App) galleryCell(c *ui.Context, f RepoFile) {
	t := c.Theme()
	cell := ui.Column(c).Width(160).Shrink(0).Gap(t.Space(1)).Padding(t.Space(0.75))
	cell.Children(func() {
		box := ui.Box(c).FillWidth().Height(104).Radius(t.Radius*1.5).Clip().
			Background(t.Background).Border(1, t.Border).
			AlignItems(ui.Center).Justify(ui.Center)
		box.Children(func() {
			if bmp := a.galleryThumbs[f.Path]; bmp != nil {
				components.Image(c, bmp).Fit(ui.Cover).Fill()
				return
			}
			components.Text(c, strings.ToUpper(strings.TrimPrefix(filepath.Ext(f.Path), "."))).
				FontSize(11).TextColor(t.TextMuted)
		})
		components.Text(c, filepath.Base(f.Path)).FontSize(12).SingleLine().Ellipsis("…")
		components.Text(c, humanSize(f.Size)).FontSize(10).TextColor(t.TextMuted)
	})
	if cell.Clicked() {
		a.openDetail(f)
	}
}

func (a *App) filtered() []RepoFile {
	q := strings.ToLower(strings.TrimSpace(a.query))
	if q == "" {
		if len(a.gallery) > galleryLimit {
			return a.gallery[:galleryLimit]
		}
		return a.gallery
	}
	out := make([]RepoFile, 0, len(a.gallery))
	for _, f := range a.gallery {
		if strings.Contains(strings.ToLower(f.Path), q) {
			out = append(out, f)
		}
	}
	return out
}

func emptyTitle(a *App) string {
	if strings.TrimSpace(a.query) != "" {
		return "没有匹配的文件"
	}
	if a.galleryLoaded {
		return "还没有文件"
	}
	return "尚未读取仓库"
}

func emptyHint(a *App) string {
	if strings.TrimSpace(a.query) != "" {
		return "换个关键词试试"
	}
	if a.galleryLoaded {
		return "上传图片后，这里会显示仓库中的图片"
	}
	return "点击下方按钮读取仓库中的图片"
}

func galleryFooter(a *App) string {
	total := len(a.gallery)
	if strings.TrimSpace(a.query) != "" {
		return "匹配 " + strconv.Itoa(len(a.visible)) + " / " + strconv.Itoa(total) + " 个文件"
	}
	if total > galleryLimit {
		return "仅展示最新 " + strconv.Itoa(galleryLimit) + " 个文件（共 " + strconv.Itoa(total) + " 个）"
	}
	return "共 " + strconv.Itoa(total) + " 个文件"
}

func (a *App) ensureGallery() {
	if a.galleryLoaded || a.galleryLoading {
		return
	}
	a.refreshGallery()
}

func (a *App) refreshGallery() {
	cfg := a.cfg
	if !repoConfigured(cfg) {
		a.status = "请先在设置中填写仓库"
		a.page = "settings"
		a.form = newSettingsForm(cfg)
		a.notify("请先在设置中填写仓库")
		return
	}
	a.galleryGen++
	gen := a.galleryGen
	a.galleryLoading = true
	a.galleryError = ""
	go func() {
		all, err := gitrepo.New(settingsFrom(cfg)).List(context.Background())
		if err != nil {
			a.update(func() {
				if a.galleryGen != gen {
					return
				}
				a.galleryLoading = false
				a.galleryError = "读取仓库失败: " + err.Error()
			})
			return
		}
		files := make([]RepoFile, 0, len(all))
		for _, f := range all {
			if isImagePath(f.Path) {
				files = append(files, RepoFile{Path: f.Path, Size: f.Size})
			}
		}
		sortFiles(files)
		visible := files
		if len(visible) > galleryLimit {
			visible = visible[:galleryLimit]
		}
		a.update(func() {
			if a.galleryGen != gen {
				return
			}
			a.gallery = files
			a.galleryThumbs = map[string]*ui.Bitmap{}
			a.galleryLoading = false
			a.galleryLoaded = true
			a.selected = -1
		})
		a.loadGalleryThumbs(cfg, visible, gen)
	}()
}

func (a *App) loadGalleryThumbs(cfg config.Config, files []RepoFile, gen int) {
	client := gitrepo.New(settingsFrom(cfg))
	sem := make(chan struct{}, 4)
	var wg sync.WaitGroup
	for _, f := range files {
		switch strings.ToLower(filepath.Ext(f.Path)) {
		case ".webm", ".svg":
			continue
		}
		wg.Add(1)
		go func(f RepoFile) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			data, err := client.Fetch(context.Background(), f.Path)
			if err != nil {
				return
			}
			a.update(func() {
				if a.galleryGen != gen {
					return
				}
				bmp, decErr := ui.DecodeBitmapScaled(data, 220)
				if decErr != nil {
					return
				}
				a.galleryThumbs[f.Path] = bmp
			})
		}(f)
	}
	wg.Wait()
}

func (a *App) openDetail(f RepoFile) {
	cfg := a.cfg
	a.detail = f
	a.detailURL = publicURL(cfg, f.Path)
	a.detailThumb = nil
	a.detailError = ""
	a.detailLoading = true
	a.detailOpen = true
	go func() {
		data, err := gitrepo.New(settingsFrom(cfg)).Fetch(context.Background(), f.Path)
		if err != nil {
			a.update(func() {
				a.detailLoading = false
				a.detailError = "加载预览失败: " + err.Error()
			})
			return
		}
		a.update(func() {
			a.detailLoading = false
			bmp, decErr := ui.DecodeBitmapScaled(data, 1200)
			if decErr != nil {
				a.detailError = "该格式无法预览，可复制直链在浏览器中打开"
				return
			}
			a.detailThumb = bmp
		})
	}()
}

func (a *App) detailDialog(c *ui.Context) {
	t := c.Theme()
	components.Dialog(c, &a.detailOpen, components.DialogOptions{Label: "文件详情"}, func(panel ui.Element) {
		panel.Width(660)
		ui.Row(c).FillWidth().AlignItems(ui.Center).Children(func() {
			ui.Column(c).Gap(2).Children(func() {
				components.Text(c, "文件详情").FontSize(16).Bold()
				components.Text(c, "预览并一键复制 Markdown、BBCode 或直链").FontSize(11).TextColor(t.TextMuted)
			})
			ui.Spacer(c)
			if components.Button(c, "关闭", components.ButtonGhost).Clicked() {
				a.detailOpen = false
			}
		})
		ui.Box(c).FillWidth().Height(320).Radius(t.Radius).Clip().Background(t.Background).
			AlignItems(ui.Center).Justify(ui.Center).Children(func() {
			switch {
			case a.detailLoading:
				components.Spinner(c, components.SpinnerSpokes)
			case a.detailThumb != nil:
				components.Image(c, a.detailThumb).Fit(ui.Contain).Fill()
			default:
				components.Text(c, a.detailError).FontSize(12).TextColor(t.TextMuted).Wrap()
			}
		})
		ui.Column(c).Gap(2).Children(func() {
			components.Text(c, a.detail.Path).FontSize(13).Bold().SingleLine().Ellipsis("…")
			components.Text(c, humanSize(a.detail.Size)).FontSize(11).TextColor(t.TextMuted)
			components.Text(c, a.detailURL).FontSize(11).TextColor(t.TextMuted).SingleLine().Ellipsis("…")
		})
		ui.Row(c).FillWidth().Wrap().Gap(t.Space(2)).AlignItems(ui.Center).Children(func() {
			name := filepath.Base(a.detail.Path)
			if components.Button(c, "复制 Markdown", components.ButtonPrimary).Clicked() {
				a.copyText(c, markdownFor(name, a.detailURL), "Markdown")
			}
			if components.Button(c, "复制 BBCode", components.ButtonSecondary).Clicked() {
				a.copyText(c, bbcodeFor(a.detailURL), "BBCode")
			}
			if components.Button(c, "复制 HTML", components.ButtonOutline).Clicked() {
				a.copyText(c, htmlFor(name, a.detailURL), "HTML")
			}
			if components.Button(c, "复制直链", components.ButtonGhost).Clicked() {
				a.copyText(c, a.detailURL, "直链")
			}
		})
	})
}
