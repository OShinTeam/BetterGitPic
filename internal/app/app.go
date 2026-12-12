package app

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"html"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/OShinTeam/BetterGitPic/internal/config"
	"github.com/OShinTeam/BetterGitPic/internal/gitrepo"
	"github.com/OShinTeam/BetterGitPic/internal/imaging"
	"github.com/OShinTeam/BetterGitPic/internal/namer"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/oneo-me/onevra/source/components"
	"github.com/oneo-me/onevra/source/icons/lucide"
	"github.com/oneo-me/onevra/source/shells/sidebar"
)

const (
	statusProcessing = "processing"
	statusReady      = "ready"
	statusUploading  = "uploading"
	statusDone       = "done"
	statusError      = "error"
)

// UploadItem is one image in the upload queue.
type UploadItem struct {
	ID         string
	SourcePath string
	Name       string
	CustomName string
	InSize     int64
	OutSize    int
	Ext        string
	Hash       string
	Width      int
	Height     int
	Animated   bool
	Status     string
	Message    string
	URL        string
	RepoPath   string
}

// Stem returns the editable base name used by the {name} placeholder.
func (it *UploadItem) Stem() string {
	if name := strings.TrimSpace(it.CustomName); name != "" {
		return name
	}
	return strings.TrimSuffix(it.Name, filepath.Ext(it.Name))
}

// RepoFile is a file listed from the target repository.
type RepoFile struct {
	Path string
	Size int64
}

// App holds all interface state; builders read it every frame.
type App struct {
	cfg   config.Config
	page  string
	win   *mygo.Window
	toast string

	items         []*UploadItem
	pendingRemove string
	payloads      map[string][]byte
	thumbs        map[string]*ui.Bitmap
	busy          bool
	progress      float64
	status        string

	gallery        []RepoFile
	visible        []RepoFile
	galleryThumbs  map[string]*ui.Bitmap
	galleryLoading bool
	galleryLoaded  bool
	galleryError   string
	galleryGen     int
	galleryScroll  ui.ScrollState
	query          string
	selected       int
	grid           components.GridState
	list           components.ListState

	detailOpen    bool
	detail        RepoFile
	detailURL     string
	detailThumb   *ui.Bitmap
	detailLoading bool
	detailError   string

	settingsScroll ui.ScrollState
	form           settingsForm
}

// New creates the application state from saved configuration.
func New(cfg config.Config) *App {
	a := &App{
		cfg:           cfg,
		page:          "upload",
		payloads:      map[string][]byte{},
		thumbs:        map[string]*ui.Bitmap{},
		status:        "等待添加图片",
		galleryThumbs: map[string]*ui.Bitmap{},
		selected:      -1,
		form:          newSettingsForm(cfg),
	}
	a.list = components.ListState{
		Key:   func(i int) any { return a.items[i].ID },
		Label: func(i int) string { return a.items[i].Name },
	}
	a.grid = components.GridState{
		Selected: &a.selected,
		Key:      func(i int) any { return a.visible[i].Path },
		Label:    func(i int) string { return a.visible[i].Path },
		OnSubmit: func(i int) {
			if i >= 0 && i < len(a.visible) {
				a.openDetail(a.visible[i])
			}
		},
	}
	return a
}

// SetWindow connects the UI to the native window for background updates.
func (a *App) SetWindow(w *mygo.Window) { a.win = w }

func (a *App) update(fn func()) {
	if a.win != nil {
		a.win.Update(fn)
		return
	}
	fn()
}

func (a *App) notify(msg string) {
	a.update(func() { a.toast = msg })
}

// Page is the shell's content builder.
func (a *App) Page(c *ui.Context) {
	if a.toast != "" {
		msg := a.toast
		a.toast = ""
		c.Toast(msg)
	}
	switch a.page {
	case "gallery":
		a.galleryPage(c)
	case "settings":
		a.settingsPage(c)
	default:
		a.uploadPage(c)
	}
	a.detailDialog(c)
}

// ContentTitle fills the shell's floating header.
func (a *App) ContentTitle(c *ui.Context) {
	components.Text(c, pageTitle(a.page)).FontSize(13).Bold().SingleLine()
}

func pageTitle(page string) string {
	switch page {
	case "gallery":
		return "图库"
	case "settings":
		return "设置"
	default:
		return "上传"
	}
}

// Navigation is the shell's sidebar builder.
func (a *App) Navigation(c *ui.Context) {
	t := c.Theme()
	ui.Column(c).Fill().Gap(t.Space(2)).
		Padding(sidebar.HeaderHeight(c)+t.Space(2), t.Space(2), t.Space(2), t.Space(2)).
		Children(func() {
			components.Sidebar(c).Children(func() {
				components.SidebarSection(c, "BetterGitPic", func() {
					if components.SidebarItem(c, "上传", lucide.Upload(), a.page == "upload").Clicked() {
						a.page = "upload"
					}
					if components.SidebarItem(c, "图库", lucide.Image(), a.page == "gallery").Clicked() {
						a.page = "gallery"
						a.ensureGallery()
					}
					if components.SidebarItem(c, "设置", lucide.Settings(), a.page == "settings").Clicked() {
						a.page = "settings"
						a.form = newSettingsForm(a.cfg)
					}
				})
			})
			ui.Spacer(c)
			ui.Column(c).FillWidth().Padding(t.Space(1.75)).Gap(3).Radius(t.Radius).
				Background(t.Text.Alpha(0.04)).Border(1, t.Border).Children(func() {
				components.Text(c, repoLabel(a.cfg)).FontSize(11).Bold().SingleLine().Ellipsis("…")
				components.Text(c, methodLabel(a.cfg)).FontSize(10).TextColor(t.TextMuted).SingleLine().Ellipsis("…")
			})
		})
}

func repoLabel(cfg config.Config) string {
	if cfg.Method == config.MethodGit && strings.TrimSpace(cfg.RemoteURL) != "" {
		return shortRemote(cfg.RemoteURL)
	}
	if cfg.Owner != "" && cfg.Repo != "" {
		return cfg.Owner + "/" + cfg.Repo
	}
	if strings.TrimSpace(cfg.RemoteURL) != "" {
		return shortRemote(cfg.RemoteURL)
	}
	return "尚未配置仓库"
}

// shortRemote trims a git remote down to host/owner/repo for display.
func shortRemote(remote string) string {
	s := strings.TrimSuffix(strings.TrimSuffix(strings.TrimSpace(remote), "/"), ".git")
	s = strings.TrimPrefix(s, "https://")
	s = strings.TrimPrefix(s, "http://")
	s = strings.TrimPrefix(s, "git@")
	return strings.Replace(s, ":", "/", 1)
}

func methodLabel(cfg config.Config) string {
	method := "GitHub API"
	if cfg.Method == config.MethodGit {
		method = "Git CLI"
	}
	return method + " · " + cfg.Branch
}

func repoLine(cfg config.Config) string {
	return repoLabel(cfg) + " · " + cfg.Branch
}

func (a *App) pageHeading(c *ui.Context, title, subtitle string) {
	t := c.Theme()
	ui.Column(c).Gap(3).Padding(0, 1, 0, 1).Children(func() {
		components.Text(c, title).FontSize(22).Bold()
		components.Text(c, subtitle).FontSize(12).TextColor(t.TextMuted)
	})
}

func (a *App) card(c *ui.Context, padding float32) ui.Element {
	t := c.Theme()
	return ui.Column(c).FillWidth().Padding(padding).Gap(t.Space(2)).
		Radius(t.Radius*1.5).Background(t.Surface).Border(1, t.Border).
		Shadow(0, 1, 4, 0, ui.RGBA(0, 0, 0, 0.05))
}

func (a *App) copyText(c *ui.Context, text, label string) {
	c.WriteClipboardThen(text, func(err error) {
		if err != nil {
			a.notify("复制失败: " + err.Error())
			return
		}
		a.notify(label + " 已复制")
	})
}

func (a *App) addPaths(paths []string) int {
	now := time.Now().UnixNano()
	var added []*UploadItem
	for i, p := range paths {
		if !imaging.IsImage(p) {
			continue
		}
		var size int64
		if info, err := os.Stat(p); err == nil {
			size = info.Size()
		}
		it := &UploadItem{
			ID:         fmt.Sprintf("%d-%d", now, i),
			SourcePath: p,
			Name:       filepath.Base(p),
			CustomName: strings.TrimSuffix(filepath.Base(p), filepath.Ext(p)),
			InSize:     size,
			Status:     statusProcessing,
			Message:    "正在压缩…",
		}
		a.items = append(a.items, it)
		added = append(added, it)
	}
	if len(added) > 0 {
		a.process(added)
	}
	return len(added)
}

func (a *App) process(items []*UploadItem) {
	cfg := a.cfg
	opts := imaging.Options{
		Quality:      cfg.Quality,
		MaxEdge:      cfg.MaxEdge,
		ConvertWebP:  cfg.ConvertWebP,
		AnimatedWebM: cfg.AnimatedWebM,
		VideoMaxEdge: cfg.VideoMaxEdge,
		VideoCRF:     cfg.VideoCRF,
		FFmpegPath:   cfg.FFmpegPath,
		SkipIfLarger: cfg.SkipIfLarger,
	}
	go func() {
		sem := make(chan struct{}, 3)
		var wg sync.WaitGroup
		for _, item := range items {
			wg.Add(1)
			go func(item *UploadItem) {
				defer wg.Done()
				sem <- struct{}{}
				defer func() { <-sem }()
				res, err := imaging.Convert(item.SourcePath, opts)
				a.update(func() {
					if err != nil {
						item.Status = statusError
						item.Message = err.Error()
						a.status = "处理失败: " + item.Name
						return
					}
					sum := sha256.Sum256(res.Data)
					item.OutSize = len(res.Data)
					item.Ext = res.Ext
					item.Hash = hex.EncodeToString(sum[:])[:12]
					item.Width = res.Width
					item.Height = res.Height
					item.Animated = res.Animated
					item.Status = statusReady
					item.Message = res.Note
					a.payloads[item.ID] = res.Data
					if src, readErr := os.ReadFile(item.SourcePath); readErr == nil {
						if bmp, decErr := ui.DecodeBitmapScaled(src, 96); decErr == nil {
							a.thumbs[item.ID] = bmp
						}
					}
					a.status = "已就绪: " + item.Name
				})
			}(item)
		}
		wg.Wait()
	}()
}

func (a *App) pickFiles() {
	win := a.win
	go func() {
		paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
			Parent:   win,
			Title:    "选择图片",
			Multiple: true,
			Filters: []mygo.FileFilter{{
				Name:       "图片",
				Extensions: []string{"png", "jpg", "jpeg", "gif", "webp", "bmp", "tif", "tiff", "apng"},
				MIMETypes:  []string{"image/*"},
			}},
		})
		if err != nil {
			a.notify("选择文件失败: " + err.Error())
			return
		}
		if len(paths) == 0 {
			return
		}
		a.update(func() {
			if n := a.addPaths(paths); n > 0 {
				a.status = fmt.Sprintf("已加入 %d 个文件", n)
			}
		})
	}()
}

func (a *App) startUpload(c *ui.Context) {
	cfg := a.cfg
	if !repoConfigured(cfg) {
		c.Toast("请先在设置中填写仓库")
		a.page = "settings"
		a.form = newSettingsForm(cfg)
		return
	}
	now := time.Now()
	used := map[string]bool{}
	var files []gitrepo.File
	var chosen []*UploadItem
	for _, it := range a.items {
		if it.Status != statusReady {
			continue
		}
		data := a.payloads[it.ID]
		if data == nil {
			continue
		}
		name, err := namer.Build(cfg.NameTemplate, it.Stem(), it.Ext, it.Hash, now)
		if err != nil {
			it.Status = statusError
			it.Message = err.Error()
			continue
		}
		full := uniquePath(namer.Join(cfg.Path, name), used)
		used[full] = true
		files = append(files, gitrepo.File{Path: full, Data: data})
		it.RepoPath = full
		chosen = append(chosen, it)
	}
	if len(files) == 0 {
		c.Toast("没有已就绪的图片")
		return
	}
	for _, it := range chosen {
		it.Status = statusUploading
		it.Message = ""
	}
	a.busy = true
	a.progress = 0
	a.status = fmt.Sprintf("正在上传 0/%d", len(files))
	go func() {
		client := gitrepo.New(settingsFrom(cfg))
		results, err := client.Upload(context.Background(), files, func(done, total int) {
			a.update(func() {
				a.progress = float64(done) / float64(total)
				a.status = fmt.Sprintf("正在上传 %d/%d", done, total)
			})
		})
		a.update(func() {
			a.busy = false
			a.progress = 0
			if err != nil {
				for _, it := range chosen {
					it.Status = statusError
					it.Message = err.Error()
				}
				a.status = "上传失败: " + err.Error()
				a.toast = "上传失败: " + err.Error()
				return
			}
			for i, res := range results {
				it := chosen[i]
				it.Status = statusDone
				it.Message = ""
				it.URL = res.URL
				it.RepoPath = res.Path
			}
			a.status = fmt.Sprintf("已上传 %d 个文件", len(results))
			a.toast = fmt.Sprintf("已上传 %d 个文件", len(results))
			a.galleryLoaded = false
		})
	}()
}

func uniquePath(p string, used map[string]bool) string {
	if !used[p] {
		return p
	}
	ext := filepath.Ext(p)
	base := strings.TrimSuffix(p, ext)
	for i := 2; ; i++ {
		candidate := fmt.Sprintf("%s-%d%s", base, i, ext)
		if !used[candidate] {
			return candidate
		}
	}
}

func settingsFrom(cfg config.Config) gitrepo.Settings {
	return gitrepo.Settings{
		Owner: cfg.Owner, Repo: cfg.Repo, Branch: cfg.Branch, Path: cfg.Path,
		Token: cfg.Token, Method: cfg.Method, RemoteURL: cfg.RemoteURL, Username: cfg.Username,
		RawTemplate: cfg.RawTemplate, ProxyPrefix: cfg.ProxyPrefix, HTTPProxy: cfg.HTTPProxy,
		CommitMessage: cfg.CommitMessage,
	}
}

func publicURL(cfg config.Config, path string) string {
	return gitrepo.New(settingsFrom(cfg)).PublicURL(path)
}

// repoConfigured reports whether the current settings can reach a repository.
func repoConfigured(cfg config.Config) bool {
	if cfg.Owner != "" && cfg.Repo != "" {
		return true
	}
	return strings.TrimSpace(cfg.RemoteURL) != ""
}

func humanSize(n int64) string {
	if n <= 0 {
		return "0 B"
	}
	units := []string{"B", "KB", "MB", "GB"}
	v := float64(n)
	i := 0
	for v >= 1024 && i < len(units)-1 {
		v /= 1024
		i++
	}
	if i == 0 {
		return fmt.Sprintf("%d B", n)
	}
	return fmt.Sprintf("%.1f %s", v, units[i])
}

func isImagePath(p string) bool {
	switch strings.ToLower(filepath.Ext(p)) {
	case ".png", ".jpg", ".jpeg", ".gif", ".webp", ".bmp", ".webm", ".svg":
		return true
	}
	return false
}

func sortFiles(files []RepoFile) {
	sort.Slice(files, func(i, j int) bool { return files[i].Path > files[j].Path })
}

func markdownFor(name, url string) string {
	name = strings.ReplaceAll(name, "]", "\\]")
	return fmt.Sprintf("![%s](%s)", name, url)
}

func bbcodeFor(url string) string {
	return "[img]" + url + "[/img]"
}

func htmlFor(name, url string) string {
	return fmt.Sprintf(`<img src="%s" alt="%s" />`, html.EscapeString(url), html.EscapeString(name))
}
