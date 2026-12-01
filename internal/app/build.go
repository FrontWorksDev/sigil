package app

import (
	"fmt"
	"io"
	"os"
	"strconv"
	"time"

	"github.com/FrontWorksDev/sigil/internal/docker"
	"github.com/FrontWorksDev/sigil/internal/runner"
	"github.com/FrontWorksDev/sigil/internal/ui"
)

// buildkitDisabled は、DOCKER_BUILDKIT で BuildKit が止められているかを返す。
// docker はこの値を真偽値（strconv.ParseBool）として読むので、"0" だけでなく "false" なども見る。
// 止められていると --progress が使えず、出力の形も違うので、演出せずにそのまま流す。
func buildkitDisabled(d Deps) bool {
	v, ok := d.LookupEnv("DOCKER_BUILDKIT")
	if !ok {
		return false
	}
	b, err := strconv.ParseBool(v)
	return err == nil && !b
}

// build はイメージを作る。ビルドコンテキストは、バイナリに埋め込んだものを一時フォルダに書き出して使う。
func build(d Deps, u *ui.UI, extra []string) error {
	ctxDir := lookup(d, "SIGIL_CONTEXT", "")
	if ctxDir == "" {
		tmp, err := os.MkdirTemp("", "sigil-build-")
		if err != nil {
			return err
		}
		defer os.RemoveAll(tmp)
		if err := d.WriteBuildContext(tmp); err != nil {
			return err
		}
		ctxDir = tmp
	}
	image := imageName(d)
	// ツールを取ってくる手順のキャッシュを毎回無効にするための値（docker.BuildArgs を参照）。
	// 値そのものに意味はなく、前回と違えばよい。
	refresh := d.Now().UTC().Format(time.RFC3339Nano)
	// 演出は、出力の形を sigil が決められるときだけにする。利用者が --progress や -q を
	// 指定したとき、BuildKit を使わないとき（--progress がない）は、今までどおりそのまま流す。
	if !u.Fancy() || docker.HasProgressFlag(extra) || buildkitDisabled(d) {
		args := docker.BuildArgs(image, d.Getuid(), d.Getgid(), refresh, extra, ctxDir)
		if err := d.Runner.Run("docker", args, buildOpts(d, d.Stdout, d.Stderr)); err != nil {
			return loref("紋章の鋳造に失敗しました", "docker build に失敗しました: %w", err)
		}
		return nil
	}

	// 出力を --progress=plain にして読み、段階と進み具合を魔法陣の横に出す
	args := docker.BuildArgs(image, d.Getuid(), d.Getgid(), refresh, append([]string{"--progress=plain"}, extra...), ctxDir)
	stages := []ui.Stage{
		{Label: "素材を集める", Note: "FROM / ビルドコンテキスト"},
		{Label: "紋章を鋳造する"},
		{Label: "紋章を刻む", Note: image},
	}
	p := &ui.Progress{}
	w := &docker.BuildWatcher{OnProgress: func(phase int, note string, ratio float64) { p.Set(phase, note, ratio) }}
	u.Banner()
	start := time.Now()
	err := u.RitualWithProgress("紋章の鋳造", image, stages, p, func(stderr io.Writer) error {
		if err := d.Runner.Run("docker", args, buildOpts(d, d.Stdout, w)); err != nil {
			// 失敗したときは、docker のログをそのまま見せる（成功したときは捨てる。長いので）
			stderr.Write(w.Log.Bytes())
			return err
		}
		return nil
	})
	if err != nil {
		return loref("紋章の鋳造に失敗しました", "docker build に失敗しました: %w", err)
	}
	u.Success("紋章 " + u.Bold(image) + " の鋳造が完了しました " + u.Dim(fmt.Sprintf("(%.1fs)", time.Since(start).Seconds())))
	return nil
}

// buildOpts は docker build に渡す入出力。sigil の呼び出しのうち、端末の入力を渡すのはここだけ。
// 利用者が付けた引数で、Dockerfile を標準入力から読むことがある（sigil build -f - ...）ため。
// 利用者が自分で打つコマンドで、ビルドコンテキストはホストのもの（設計書 24 章）。
func buildOpts(d Deps, stdout, stderr io.Writer) runner.Opts {
	return runner.Opts{Stdin: d.Stdin, Stdout: stdout, Stderr: stderr}
}
