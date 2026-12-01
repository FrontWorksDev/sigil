package app

import (
	"bytes"

	"github.com/FrontWorksDev/sigil/internal/docker"
	"github.com/FrontWorksDev/sigil/internal/runner"
	"github.com/FrontWorksDev/sigil/internal/ui"
)

// ls は sigil のコンテナの一覧を出す。標準出力が端末なら、状態ごとに印と色を付ける。
// パイプやリダイレクトでは、今までどおり docker ps の表をそのまま出す（スクリプトで読めるように）。
func ls(d Deps) error {
	out := newStdoutUI(d)
	if !out.Fancy() {
		return d.Runner.Run("docker", docker.LsArgs(), runner.Opts{Stdout: d.Stdout, Stderr: d.Stderr})
	}
	var buf bytes.Buffer
	if err := d.Runner.Run("docker", docker.LsRowsArgs(), runner.Opts{Stdout: &buf, Stderr: d.Stderr}); err != nil {
		return err
	}
	var realms []ui.Realm
	for _, r := range docker.ParseLs(buf.String()) {
		realms = append(realms, ui.Realm{Name: r.Name, State: r.State, Status: r.Status, Project: r.Project})
	}
	out.Realms(realms)
	return nil
}
