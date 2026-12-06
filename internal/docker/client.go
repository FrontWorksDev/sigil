package docker

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"strings"

	"github.com/FrontWorksDev/sigil/internal/project"
	"github.com/FrontWorksDev/sigil/internal/runner"
)

// State はコンテナの状態。
type State int

const (
	Missing State = iota
	Running
	Stopped
)

// Client は docker の操作をまとめる。
type Client struct {
	R      runner.Runner
	Stderr io.Writer // docker の標準エラーを見せる先。nil なら捨てる
}

func (c Client) run(stdout io.Writer, args ...string) error {
	return c.R.Run("docker", args, runner.Opts{Stdout: stdout, Stderr: c.Stderr})
}

// Info は、コンテナの状態と、入るときに見るラベル。
type Info struct {
	State State
	// Layout は sigil.layout の値。
	Layout string
	// ClaudeShared は sigil.claude の値（作成時に渡した神託のパス。なければ空）。
	// docker ps で一緒に読むのは、入るたびに docker container inspect を増やさないため（22 章）。
	ClaudeShared string
	// Git は sigil.git の値（"1" / "0"。このラベルより前に作ったコンテナでは空）。25 章
	Git string
	// Networks は、つながっているネットワークの名前（docker ps の {{.Networks}}。カンマ区切り）。26 章
	Networks string
}

// OnlyProjectNetwork は、コンテナがプロジェクトごとのネットワーク（container の NetworkName）だけに
// つながっているかを返す（26 章）。
//
// layout 6 で作ったコンテナでも、ホストで docker network connect されたり、既定の bridge に
// つながれたりすると、ほかのプロジェクトのコンテナの、公開していないポートに届く。作り直しの案内を出すために使う。
func (i Info) OnlyProjectNetwork(container string) bool {
	return i.Networks == NetworkName(container)
}

// Info はコンテナの状態とラベルを返す。
//
// docker container inspect は、コンテナがないときも、docker が使えないときも、
// 空行を出力して失敗する。出力で判定すると「存在する」と誤判定し（シェル版で実際に起きた不具合）、
// 失敗をすべて「ない」とすると、Docker Desktop が止まっているときに誤った案内になる。
// そこで docker ps を使う。コンテナがなければ成功して何も出力せず、docker の異常は終了コードで分かる。
func (c Client) Info(name string) (Info, error) {
	var out bytes.Buffer
	args := []string{"ps", "-a", "--filter", "name=" + name,
		"--format", "{{.Names}}\t{{.State}}\t{{.Label \"" + LayoutLabel + "\"}}\t{{.Label \"" + ClaudeLabel + "\"}}\t{{.Label \"" + GitLabel + "\"}}\t{{.Networks}}"}
	if err := c.R.Run("docker", args, runner.Opts{Stdout: &out}); err != nil {
		return Info{}, fmt.Errorf("docker に接続できません。Docker Desktop が起動しているか確認してください（%w）", err)
	}
	for _, line := range strings.Split(out.String(), "\n") {
		fields := strings.Split(line, "\t")
		// name フィルタは部分一致なので、名前が完全に一致する行だけを見る。
		// 神託のパスにタブはない（作成時に checkPrintable で確かめている）。ネットワークの名前にもタブはないので、列は 6 つまで
		if len(fields) < 3 || len(fields) > 6 || fields[0] != name {
			continue
		}
		info := Info{State: Stopped, Layout: fields[2]}
		if fields[1] == "running" {
			info.State = Running
		}
		if len(fields) >= 4 {
			info.ClaudeShared = fields[3]
		}
		if len(fields) >= 5 {
			info.Git = fields[4]
		}
		if len(fields) == 6 {
			info.Networks = fields[5]
		}
		return info, nil
	}
	return Info{State: Missing}, nil
}

// Inspect はコンテナの状態と、layout ラベルの値を返す（Info の一部）。
func (c Client) Inspect(name string) (State, string, error) {
	info, err := c.Info(name)
	return info.State, info.Layout, err
}

// ReadOnlyMounts は、コンテナの作成時に承認した ro のマウント（ReadOnlyLabel）を返す。ラベルがなければ nil。
//
// 読めないときはエラーにする。確かめられないまま docker start すると、差し替えられたパスを
// マウントしかねないため（呼ぶ側は起動しない）。
func (c Client) ReadOnlyMounts(name string) ([]project.Mount, error) {
	labels, err := c.containerLabels(name)
	if err != nil {
		return nil, err
	}
	return DecodeReadOnly(labels[ReadOnlyLabel])
}

// HasReadOnlyMount は、コンテナに、dest への読み取り専用のマウントがあるかを返す。
// sigil.git ラベルより前に作ったコンテナで、.git が読み取り専用でマウントされているかを確かめるために使う（25 章）。
func (c Client) HasReadOnlyMount(name, dest string) (bool, error) {
	var out bytes.Buffer
	args := []string{"container", "inspect", "--format", "{{json .Mounts}}", name}
	if err := c.R.Run("docker", args, runner.Opts{Stdout: &out}); err != nil {
		return false, fmt.Errorf("%s のマウントを読めません（%w）", name, err)
	}
	var ms []struct {
		Destination string
		RW          bool
	}
	if err := json.Unmarshal(bytes.TrimSpace(out.Bytes()), &ms); err != nil {
		return false, fmt.Errorf("%s のマウントを読めません（%w）", name, err)
	}
	for _, m := range ms {
		if m.Destination == dest && !m.RW {
			return true, nil
		}
	}
	return false, nil
}

// ImageExists はイメージがあるかを返す。
func (c Client) ImageExists(image string) bool {
	return c.R.Run("docker", []string{"image", "inspect", image}, runner.Opts{}) == nil
}

// Create はコンテナを作る。標準出力（コンテナ ID）は捨て、標準エラーは見せる。
//
// SecretEnv（キーチェーンから読んだ値など）は、argv ではなく環境で docker に渡す
// （argv の -e には名前だけを載せる）。
func (c Client) Create(s RunSpec) error {
	return c.R.Run("docker", RunArgs(s), runner.Opts{Env: s.SecretEnv, Stderr: c.Stderr})
}

// Start は停止中のコンテナを起動する。
func (c Client) Start(name string) error {
	return c.run(nil, "start", name)
}

// Remove はコンテナを削除する。
// docker rm -f は、版によっては存在しないコンテナでも成功するので、
// 「なかった」かどうかは呼ぶ側が Inspect で判定する。
func (c Client) Remove(name string) error {
	return c.run(nil, "rm", "-f", name)
}

// SetupWakaTime は、コンテナに WAKATIME_API_KEY が渡っていれば ~/.wakatime.cfg を作る。
// キーはコンテナ内の環境変数から読ませ、ホストのコマンドラインには載せない。
func (c Client) SetupWakaTime(name string) error {
	if c.run(nil, "exec", name, "sh", "-c", `[ -n "${WAKATIME_API_KEY:-}" ]`) != nil {
		return nil
	}
	return c.run(nil, "exec", name, "sh", "-c",
		`umask 077; printf "[settings]\napi_key = %s\n" "$WAKATIME_API_KEY" > "$HOME/.wakatime.cfg"`)
}
