package main

import (
	"log"

	"github.com/OShinTeam/BetterGitPic/internal/app"
	"github.com/OShinTeam/BetterGitPic/internal/config"
	"github.com/egoist/mygo"
	"github.com/oneo-me/onevra/source/shells/sidebar"
	"github.com/oneo-me/onevra/source/theme"
)

func main() {
	cfg, err := config.Load()
	if err != nil {
		log.Printf("读取配置失败: %v", err)
	}
	mygo.App.SetName("BetterGitPic")
	mygo.App.WhenReady(func() {
		a := app.New(cfg)
		shell := sidebar.NewShell(sidebar.ShellOptions{
			Title:        "BetterGitPic",
			Width:        1200,
			Height:       800,
			MinWidth:     960,
			MinHeight:    620,
			StateKey:     "main",
			LeftWidth:    212,
			LeftMinWidth: 180,
			LeftMaxWidth: 320,
			Theme:        theme.Onevra,
			Left:         a.Navigation,
			Content:      a.Page,
			ContentTitle: a.ContentTitle,
		})
		a.SetWindow(shell.Window())
		shell.Window().OnClosed(func() { mygo.App.Quit() })
	})
	if err := mygo.App.Run(); err != nil {
		log.Fatal(err)
	}
}
