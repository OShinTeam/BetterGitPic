package gitrepo

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func runGit(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
}

func TestGitProviderUploadListDownload(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	root := t.TempDir()
	bare := filepath.Join(root, "repo.git")
	seed := filepath.Join(root, "seed")
	runGit(t, root, "init", "--bare", bare)
	runGit(t, root, "init", "-b", "main", seed)
	if err := os.WriteFile(filepath.Join(seed, "README.md"), []byte("seed\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runGit(t, seed, "add", ".")
	runGit(t, seed, "-c", "user.name=T", "-c", "user.email=t@t", "commit", "-m", "init")
	runGit(t, seed, "remote", "add", "origin", bare)
	runGit(t, seed, "push", "origin", "main")

	client := New(Settings{
		Owner: "o", Repo: "r", Branch: "main", Method: "git",
		RemoteURL: bare, CommitMessage: "test {count}",
	})
	if dir, err := client.repoDir(); err == nil {
		defer os.RemoveAll(dir)
	}
	ctx := context.Background()
	data := []byte("hello-webp")
	results, err := client.Upload(ctx, []File{{Path: "images/a.webp", Data: data}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(results) != 1 || results[0].URL == "" {
		t.Fatalf("unexpected results: %+v", results)
	}

	files, err := client.List(ctx)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, f := range files {
		if f.Path == "images/a.webp" && f.Size == int64(len(data)) {
			found = true
		}
	}
	if !found {
		t.Fatalf("uploaded file not listed: %+v", files)
	}

	got, err := client.Download(ctx, "images/a.webp")
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != string(data) {
		t.Fatalf("downloaded %q, want %q", got, data)
	}

	if _, err := client.Upload(ctx, []File{{Path: "images/a.webp", Data: data}}, nil); err != nil {
		t.Fatalf("re-uploading identical content should succeed: %v", err)
	}
}
