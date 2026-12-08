package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"path"
	"strconv"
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
	statusModelMax   = 15
	statusVersionMax = 20

	// statusGaugeSteps は、リミットのゲージの段の数。
	statusGaugeSteps = 10
)

// 見た目は、利用者がホストで使っているステータスラインに合わせる（設計書 27 章）。
// 色とアイコンは sigil-check が出す固定の文字で、外から来る値は clean を通してからこの間に挟む
// （値の中に ESC は残らないので、値から色や端末の動きを変えることはできない）。
const (
	ansiCyan    = "\033[96m" // プロジェクト名
	ansiGreen   = "\033[92m" // モデル
	ansiMagenta = "\033[95m" // 版
	ansiRed     = "\033[91m" // リミット（80% 以上）
	ansiOrange  = "\033[33m" // リミット
	ansiGray    = "\033[90m" // 区切り
	ansiDim     = "\033[2m"  // 全体を少し暗く
	ansiReset   = "\033[0m"

	// ansiBadge は、先頭のコンテナの目印の色（太字の明るい青）。ホストの行にない色で、DIM の外に置く。
	ansiBadge = "\033[1;94m"
)

// statusBadge は、行の先頭に出すコンテナの目印。ホストのステータスラインと見た目を合わせたので、
// 目印がないと、いまホストとコンテナのどちらの Claude Code にいるのか分かりにくい（設計書 27 章）。
// sigil-check が出す固定の文字で、プロジェクトのコードからは変えられない。
const statusBadge = ansiBadge + "🐳 sigil" + ansiReset

// statusSep は項目の区切り、statusRateSep は 5 時間と週間のリミットの間の区切り。
const (
	statusSep     = " " + ansiGray + "|" + ansiReset + " "
	statusRateSep = " " + ansiGray + "·" + ansiReset + " "
)

// statusInput は、使う項目だけを取り出す。used_percentage は json.RawMessage で受け、自分で数値として読む
// （any で受けると、float64 に収まらない数（1e400）が、エラーと一緒に 0 として入り、0% と出てしまうため）。
//
// encoding/json は項目名の大文字と小文字を区別せず（"VERSION" でも Version が埋まる）、同じ名前が
// 2 つあれば後のものが勝つ。この JSON を作るのは Claude Code で、プロジェクトのコードが入力を作る
// 経路はないので、受け入れる（どの値も clean を通し、表示にしか使わない。設計書 27 章）。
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
	UsedPercentage json.RawMessage `json:"used_percentage"`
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
	// 型の違う項目（*json.UnmarshalTypeError）は、その項目だけを飛ばし、読めた項目で表示を続ける
	// （encoding/json は型の違いがあっても最後まで読み、読めた項目を埋めてから最初の型の違いを返す）。
	// Claude Code の版が上がって 1 つの項目の型が変わっても、行がまるごと消えないようにするため。
	// 構文の誤りなど、ほかのエラーは何も埋めずに返るので、何も出さない。
	var in statusInput
	if err := json.Unmarshal(data, &in); err != nil {
		var typeErr *json.UnmarshalTypeError
		if !errors.As(err, &typeErr) {
			return
		}
	}
	if line := statusLine(in); line != "" {
		fmt.Fprintln(w, line)
	}
}

// statusLine は、表示する 1 行を組み立てる。現在のディレクトリ（プロジェクトの中の相対パス）は出さない。
func statusLine(in statusInput) string {
	var items []string
	if p := projectName(in.Workspace.ProjectDir); p != "" {
		items = append(items, ansiCyan+p+ansiReset)
	}
	if m := clean(in.Model.DisplayName, statusModelMax); m != "" {
		items = append(items, ansiGreen+"🤖"+m+ansiReset)
	}
	if v := clean(in.Version, statusVersionMax); v != "" {
		items = append(items, ansiMagenta+"🔖v"+v+ansiReset)
	}
	var rates []string
	if p, ok := percentage(in.RateLimits.FiveHour.UsedPercentage); ok {
		rates = append(rates, gauge("SES", p))
	}
	if p, ok := percentage(in.RateLimits.SevenDay.UsedPercentage); ok {
		rates = append(rates, gauge("WK", p))
	}
	if len(rates) > 0 {
		items = append(items, strings.Join(rates, statusRateSep))
	}
	if len(items) == 0 {
		return ""
	}
	// 目印は DIM の外に置き、暗くならないようにする（ひと目でコンテナと分かるように）
	return statusBadge + statusSep + ansiDim + strings.Join(items, statusSep) + ansiReset
}

// gauge は、リミットの使用量を「SES ▰▰▱▱▱▱▱▱▱▱ 24%」の形にする。50% 以上で ⚠️、80% 以上で 🔥 と赤を付ける。
// pct は percentage が返した 0〜100 の整数。
func gauge(label string, pct int) string {
	filled := (pct + 5) / statusGaugeSteps // 段の数は四捨五入（ホストの設定と同じ）
	if filled > statusGaugeSteps {
		filled = statusGaugeSteps
	}
	color, icon := ansiOrange, ""
	switch {
	case pct >= 80:
		color, icon = ansiRed, "🔥 "
	case pct >= 50:
		icon = "⚠️ "
	}
	bar := strings.Repeat("▰", filled) + strings.Repeat("▱", statusGaugeSteps-filled)
	return fmt.Sprintf("%s%s%s %s %d%%%s", color, icon, label, bar, pct, ansiReset)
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

// percentage は、0〜100 の数値なら整数に切り捨てて返す。それ以外（文字列、null、範囲外）は出さない。
// 丸めると 99.5 が 100% になり、まだ上限に達していないのに止められたように見えるので、切り捨てる。
//
// raw は Unmarshal が構文を確かめたあとの 1 つの JSON の値。数値（先頭が - か数字）のときだけ ParseFloat で読む
// （JSON の数値の書き方は ParseFloat が受け付ける範囲に収まる。float64 に収まらなければ ErrRange で出さない）。
func percentage(raw json.RawMessage) (int, bool) {
	if len(raw) == 0 || (raw[0] != '-' && (raw[0] < '0' || raw[0] > '9')) {
		return 0, false
	}
	f, err := strconv.ParseFloat(string(raw), 64)
	if err != nil || f < 0 || f > 100 {
		return 0, false
	}
	return int(math.Floor(f)), true
}
