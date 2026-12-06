package main

import (
	"encoding/json"
	"fmt"
	"io"
	"path"
	"strings"
)

// sigil-check statusline は、Claude Code のステータスライン（statusLine）を 1 行で出す（設計書 27 章、issue #46）。
//
// 神託の managed-settings.json から、絶対パス（/usr/local/bin/sigil-check statusline）で呼んでもらう。
// ステータスラインは画面を更新するたびに実行されるので、プロジェクトが書き込める場所（~/.local/bin、~/.claude、
// /workspace など）のスクリプトを呼ぶと、書き換えられたものがそのコンテナで動き続ける。イメージの root 所有の
// 場所にあるこのコマンドなら、プロジェクトのコードからは書き換えられない。
//
// 入力（Claude Code が標準入力に渡す JSON）は、同じコンテナのプロジェクトのコードが影響しうる値
// （フォルダ名など）を含むので、信頼しない。値は clean を通し、分からないものは出さない（11 章と同じ考え方）。
// 点検（check）とは違い、ファイルもネットワークも環境変数も見ない。画面の更新のたびに動くので、速く終わらせる。

const (
	// statusInputMax は、標準入力から読む上限。ふつうの入力は数 KiB。超えたら何も出さない
	statusInputMax = 64 << 10

	statusProjectMax = 40
	statusModelMax   = 40
	statusVersionMax = 20
)

// statusSep は項目の区切り。
const statusSep = " │ "

// statusInput は、使う項目だけを取り出す。used_percentage は any で受け、数値のときだけ使う
// （型を決めると、文字列が来たときに入力全体の読み込みが失敗し、ほかの項目まで出なくなるため）。
type statusInput struct {
	Model struct {
		DisplayName string `json:"display_name"`
	} `json:"model"`
	Workspace struct {
		ProjectDir string `json:"project_dir"`
	} `json:"workspace"`
	Version    string `json:"version"`
	RateLimits struct {
		FiveHour statusWindow `json:"five_hour"`
		SevenDay statusWindow `json:"seven_day"`
	} `json:"rate_limits"`
}

type statusWindow struct {
	UsedPercentage any `json:"used_percentage"`
}

// statuslineSafe は statusline を実行し、想定外の panic では何も出さずに終了コード 1 を返す
// （0 でない終了コードでは、Claude Code はステータスラインを空にする）。
func statuslineSafe(r io.Reader, w io.Writer) (code int) {
	defer func() {
		if recover() != nil {
			code = 1
		}
	}()
	statusline(r, w)
	return 0
}

// statusline は r の JSON を読み、w に 1 行を書く。入力が壊れていれば何も書かない。
func statusline(r io.Reader, w io.Writer) {
	data, err := io.ReadAll(io.LimitReader(r, statusInputMax+1))
	if err != nil || len(data) > statusInputMax {
		return
	}
	var in statusInput
	if err := json.Unmarshal(data, &in); err != nil {
		return
	}
	if line := statusLine(in); line != "" {
		fmt.Fprintln(w, line)
	}
}

// statusLine は、表示する 1 行を組み立てる。現在のディレクトリ（プロジェクトの中の相対パス）は出さない。
func statusLine(in statusInput) string {
	var items []string
	if p := projectName(in.Workspace.ProjectDir); p != "" {
		items = append(items, p)
	}
	if m := clean(in.Model.DisplayName, statusModelMax); m != "" {
		items = append(items, m)
	}
	if v := clean(in.Version, statusVersionMax); v != "" {
		items = append(items, "v"+v)
	}
	if p, ok := percentage(in.RateLimits.FiveHour.UsedPercentage); ok {
		items = append(items, "5h "+p)
	}
	if p, ok := percentage(in.RateLimits.SevenDay.UsedPercentage); ok {
		items = append(items, "7d "+p)
	}
	return strings.Join(items, statusSep)
}

// projectName は、プロジェクトのフォルダの最後の段（コンテナでは /workspace/<フォルダ名>）。
func projectName(dir string) string {
	if dir == "" {
		return ""
	}
	base := path.Base(dir)
	if base == "/" || base == "." {
		return ""
	}
	return clean(base, statusProjectMax)
}

// percentage は、0〜100 の数値なら整数に丸めた "42%" を返す。それ以外（文字列、null、範囲外）は出さない。
func percentage(v any) (string, bool) {
	f, ok := v.(float64)
	if !ok || f < 0 || f > 100 {
		return "", false
	}
	return fmt.Sprintf("%.0f%%", f), true
}
