package gitrepo

import (
	"bytes"
	"context"
	"crypto/sha1"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

var repoLocks sync.Map // map[string]*sync.Mutex

func lockFor(dir string) *sync.Mutex {
	v, _ := repoLocks.LoadOrStore(dir, &sync.Mutex{})
	return v.(*sync.Mutex)
}

func (c *Client) repoDir() (string, error) {
	base, err := os.UserCacheDir()
	if err != nil {
		return "", err
	}
	sum := sha1.Sum([]byte(c.settings.Remote() + "|" + c.settings.Branch))
	return filepath.Join(base, "BetterGitPic", "repos", hex.EncodeToString(sum[:])), nil
}

func (c *Client) gitAuthArgs() []string {
	if c.settings.Token == "" {
		return nil
	}
	user := c.settings.Username
	if user == "" {
		user = "oauth2"
	}
	cred := base64.StdEncoding.EncodeToString([]byte(user + ":" + c.settings.Token))
	return []string{"-c", "http.extraHeader=Authorization: Basic " + cred}
}

func (c *Client) gitEnv() []string {
	env := append(os.Environ(), "GIT_TERMINAL_PROMPT=0", "LANG=C", "LC_ALL=C")
	if proxy := strings.TrimSpace(c.settings.HTTPProxy); proxy != "" {
		env = append(env, "HTTP_PROXY="+proxy, "HTTPS_PROXY="+proxy, "http_proxy="+proxy, "https_proxy="+proxy)
	}
	return env
}

func (c *Client) gitRun(ctx context.Context, dir string, extra []string, args ...string) (string, error) {
	if _, ok := ctx.Deadline(); !ok {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, 2*time.Minute)
		defer cancel()
	}
	full := append(append([]string{}, extra...), args...)
	cmd := exec.CommandContext(ctx, "git", full...)
	if dir != "" {
		cmd.Dir = dir
	}
	cmd.Env = c.gitEnv()
	cmd.SysProcAttr = sysProcAttr()
	var buf bytes.Buffer
	cmd.Stdout = &buf
	cmd.Stderr = &buf
	if err := cmd.Start(); err != nil {
		if errors.Is(err, exec.ErrNotFound) {
			return "", errors.New("未找到 git，请先安装 Git")
		}
		return "", err
	}
	// Keep git in a job object so it dies with this process.
	attachToJob(cmd)
	err := cmd.Wait()
	text := c.redact(strings.TrimSpace(buf.String()))
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		if text == "" {
			text = "git 操作超时"
		}
		return text, errors.New("git 操作超时，请检查网络或在设置中填写 HTTP 代理")
	}
	if err != nil {
		if text == "" {
			text = err.Error()
		}
		if strings.Contains(text, "executable file not found") {
			return text, errors.New("未找到 git，请先安装 Git")
		}
		return text, fmt.Errorf("%s", text)
	}
	return text, nil
}

func (c *Client) redact(s string) string {
	if c.settings.Token != "" {
		s = strings.ReplaceAll(s, c.settings.Token, "***")
	}
	return s
}

// clearStaleLocks removes lock files left behind by an interrupted git
// process. Callers must hold the repository lock, so no git command of this
// process is using them.
func clearStaleLocks(dir string) {
	gitDir := filepath.Join(dir, ".git")
	_ = filepath.WalkDir(gitDir, func(p string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() && strings.HasSuffix(d.Name(), ".lock") {
			_ = os.Remove(p)
		}
		return nil
	})
}

// isGitRepo reports whether dir holds a usable clone. An interrupted clone
// leaves HEAD pointing at refs/heads/.invalid, which git cannot commit to.
func isGitRepo(dir string) bool {
	data, err := os.ReadFile(filepath.Join(dir, ".git", "HEAD"))
	if err != nil {
		return false
	}
	head := strings.TrimSpace(string(data))
	return head != "" && !strings.Contains(head, ".invalid")
}

func (c *Client) ensureRepo(ctx context.Context, refresh bool) (string, error) {
	remote := c.settings.Remote()
	if remote == "" {
		return "", errors.New("请填写仓库地址")
	}
	dir, err := c.repoDir()
	if err != nil {
		return "", err
	}
	lock := lockFor(dir)
	lock.Lock()
	defer lock.Unlock()
	if isGitRepo(dir) {
		if !refresh {
			return dir, nil
		}
		clearStaleLocks(dir)
		if _, err := c.gitRun(ctx, dir, c.gitAuthArgs(), "fetch", "--depth", "1", "origin", c.settings.Branch); err != nil {
			return "", fmt.Errorf("拉取仓库失败: %w", err)
		}
		// checkout -B also repairs a detached or broken HEAD, which would make
		// the following commit fail.
		if _, err := c.gitRun(ctx, dir, nil, "checkout", "-f", "-B", c.settings.Branch, "FETCH_HEAD"); err != nil {
			return "", fmt.Errorf("更新工作区失败: %w", err)
		}
		return dir, nil
	}
	// Remove a broken or partial cache before cloning again.
	if _, statErr := os.Stat(dir); statErr == nil {
		if err := os.RemoveAll(dir); err != nil {
			return "", err
		}
	}
	if err := os.MkdirAll(filepath.Dir(dir), 0o755); err != nil {
		return "", err
	}
	args := append(c.gitAuthArgs(), "clone", "--depth", "1", "--single-branch", "--branch", c.settings.Branch, remote, dir)
	cloneCtx, cancel := context.WithTimeout(ctx, 10*time.Minute)
	defer cancel()
	if _, err := c.gitRun(cloneCtx, "", nil, args...); err != nil {
		_ = os.RemoveAll(dir)
		return "", fmt.Errorf("克隆仓库失败: %w", err)
	}
	return dir, nil
}

func safeRepoPath(p string) (string, error) {
	p = strings.ReplaceAll(strings.TrimSpace(p), "\\", "/")
	p = strings.TrimPrefix(p, "/")
	clean := path.Clean(p)
	if clean == "." || clean == "" || strings.HasPrefix(clean, "../") || strings.Contains(clean, "/../") {
		return "", fmt.Errorf("非法文件路径: %s", p)
	}
	return clean, nil
}

func (c *Client) uploadGit(ctx context.Context, files []File, progress func(done, total int)) ([]Result, error) {
	dir, err := c.ensureRepo(ctx, true)
	if err != nil {
		return nil, err
	}
	lock := lockFor(dir)
	lock.Lock()
	defer lock.Unlock()
	clearStaleLocks(dir)

	paths := make([]string, 0, len(files))
	for i, f := range files {
		rel, err := safeRepoPath(f.Path)
		if err != nil {
			return nil, err
		}
		target := filepath.Join(dir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return nil, err
		}
		if err := os.WriteFile(target, f.Data, 0o644); err != nil {
			return nil, err
		}
		paths = append(paths, rel)
		progress(i+1, len(files))
	}
	if _, err := c.gitRun(ctx, dir, nil, append([]string{"add", "--"}, paths...)...); err != nil {
		return nil, fmt.Errorf("git add 失败: %w", err)
	}
	message := replaceCount(c.settings.CommitMessage, len(files))
	if strings.TrimSpace(message) == "" {
		message = fmt.Sprintf("chore: upload %d image(s)", len(files))
	}
	identity := []string{
		"-c", "user.name=BetterGitPic",
		"-c", "user.email=bettergitpic@users.noreply.github.com",
	}
	if _, err := c.gitRun(ctx, dir, identity, "commit", "-m", message); err != nil {
		if strings.Contains(err.Error(), "nothing to commit") || strings.Contains(err.Error(), "no changes added") {
			// Files already exist with the same content.
		} else {
			return nil, fmt.Errorf("git commit 失败: %w", err)
		}
	}
	if out, err := c.gitRun(ctx, dir, c.gitAuthArgs(), "push", "origin", "HEAD:refs/heads/"+c.settings.Branch); err != nil {
		return nil, fmt.Errorf("git push 失败: %s", out)
	}
	results := make([]Result, len(files))
	for i, f := range files {
		results[i] = Result{Path: f.Path, URL: c.PublicURL(f.Path)}
	}
	return results, nil
}

func (c *Client) listGit(ctx context.Context) ([]RemoteFile, error) {
	dir, err := c.ensureRepo(ctx, true)
	if err != nil {
		return nil, err
	}
	var files []RemoteFile
	err = filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if d.Name() == ".git" {
				return filepath.SkipDir
			}
			return nil
		}
		rel, err := filepath.Rel(dir, p)
		if err != nil {
			return err
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		files = append(files, RemoteFile{Path: filepath.ToSlash(rel), Size: info.Size()})
		return nil
	})
	if err != nil {
		return nil, err
	}
	sort.Slice(files, func(i, j int) bool { return files[i].Path < files[j].Path })
	return files, nil
}

func (c *Client) downloadGit(ctx context.Context, p string) ([]byte, error) {
	dir, err := c.ensureRepo(ctx, false)
	if err != nil {
		return nil, err
	}
	rel, err := safeRepoPath(p)
	if err != nil {
		return nil, err
	}
	return os.ReadFile(filepath.Join(dir, filepath.FromSlash(rel)))
}

func (c *Client) testGit(ctx context.Context) error {
	remote := c.settings.Remote()
	if remote == "" {
		return errors.New("请填写仓库地址")
	}
	if u, err := url.Parse(remote); err == nil {
		u.User = nil
		remote = u.String()
	}
	out, err := c.gitRun(ctx, "", c.gitAuthArgs(), "ls-remote", remote, "refs/heads/"+c.settings.Branch)
	if err != nil {
		return fmt.Errorf("连接仓库失败: %w", err)
	}
	if strings.TrimSpace(out) == "" {
		return fmt.Errorf("仓库可访问，但分支 %s 不存在", c.settings.Branch)
	}
	return nil
}
