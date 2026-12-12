package gitrepo

import "testing"

func TestPublicURL(t *testing.T) {
	base := Settings{Owner: "o", Repo: "r", Branch: "main", RawTemplate: "https://raw.githubusercontent.com/{owner}/{repo}/{branch}/{path}"}
	cases := []struct {
		proxy string
		want  string
	}{
		{"", "https://raw.githubusercontent.com/o/r/main/images/a.webp"},
		{"https://ghproxy.net/", "https://ghproxy.net/https://raw.githubusercontent.com/o/r/main/images/a.webp"},
		{"https://ghproxy.net", "https://ghproxy.net/https://raw.githubusercontent.com/o/r/main/images/a.webp"},
		{"https://img.example.com", "https://img.example.com/https://raw.githubusercontent.com/o/r/main/images/a.webp"},
	}
	for _, tc := range cases {
		s := base
		s.ProxyPrefix = tc.proxy
		if got := New(s).PublicURL("images/a.webp"); got != tc.want {
			t.Errorf("proxy %q: got %q, want %q", tc.proxy, got, tc.want)
		}
	}
}

func TestRawURLDerivesOwnerFromRemote(t *testing.T) {
	s := Settings{Branch: "main", RemoteURL: "https://github.com/oneo-me/pics.git"}
	want := "https://raw.githubusercontent.com/oneo-me/pics/main/images/a.webp"
	if got := New(s).RawURL("images/a.webp"); got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestImageURLGitHubOnly(t *testing.T) {
	s := Settings{Owner: "o", Repo: "r", Branch: "main", ProxyPrefix: "https://ghproxy.net/"}
	s.Method = "github"
	if got := New(s).ImageURL("a.webp"); got == "" {
		t.Fatal("github repository should use the proxy")
	}
	s.Method = "git"
	if got := New(s).ImageURL("a.webp"); got != "" {
		t.Fatalf("git repository should not use the proxy, got %q", got)
	}
}
