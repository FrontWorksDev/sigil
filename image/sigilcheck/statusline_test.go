package main

import (
	"regexp"
	"strings"
	"testing"
)

// sgrRe は、sigil-check が自分で出す色の指定（ESC [ 数字 m）。
var sgrRe = regexp.MustCompile("\x1b\\[[0-9;]*m")

// badgePlain は、色の指定を除いた先頭の目印と区切り。
const badgePlain = "🐳 sigil | "

// runStatusline は、出力から色の指定と先頭の目印を除いた文字列（plain）を返す。
// 何かを出すときは必ず目印が先頭にあることを、ここで全テストについて確かめる。
// 色の並びは TestStatuslineColors で確かめる。
func runStatusline(t *testing.T, in string) (string, int) {
	t.Helper()
	var b strings.Builder
	code := statuslineSafe(strings.NewReader(in), &b)
	plain := sgrRe.ReplaceAllString(b.String(), "")
	if plain == "" {
		return "", code
	}
	if !strings.HasPrefix(plain, badgePlain) {
		t.Errorf("先頭にコンテナの目印がない: %q", plain)
		return plain, code
	}
	return strings.TrimPrefix(plain, badgePlain), code
}

func TestStatuslineAll(t *testing.T) {
	in := `{
		"model": {"id": "claude-opus-5-5", "display_name": "Opus 5.5"},
		"workspace": {"current_dir": "/workspace/proj/sub", "project_dir": "/workspace/proj"},
		"version": "2.1.337",
		"rate_limits": {
			"five_hour": {"used_percentage": 23.5, "resets_at": 1738425600},
			"seven_day": {"used_percentage": 41.2, "resets_at": 1738857600}
		}
	}`
	got, code := runStatusline(t, in)
	if code != 0 {
		t.Errorf("終了コード = %d, want 0", code)
	}
	want := "proj | 🤖Opus 5.5 | 🔖v2.1.337 | SES ▰▰▱▱▱▱▱▱▱▱ 23% · WK ▰▰▰▰▱▱▱▱▱▱ 41%\n"
	if got != want {
		t.Errorf("出力 = %q, want %q", got, want)
	}
	// 現在のディレクトリ（プロジェクトの中の相対パス）は出さない
	if strings.Contains(got, "sub") || strings.Contains(got, "📁") {
		t.Errorf("現在のディレクトリが出た: %q", got)
	}
}

func TestStatuslineColors(t *testing.T) {
	// 先頭のコンテナの目印は太字の青で、DIM の外に置く（ホストの行と見分けるため）。
	// その後ろの色の並びはホストのステータスラインと同じ（全体を DIM で囲み、項目ごとに色を付けて戻す）
	in := `{"model":{"display_name":"Opus"},"workspace":{"project_dir":"/workspace/p"},"version":"1",
		"rate_limits":{"five_hour":{"used_percentage":10},"seven_day":{"used_percentage":90}}}`
	var b strings.Builder
	statuslineSafe(strings.NewReader(in), &b)
	sep := " \x1b[90m|\x1b[0m "
	want := "\x1b[1;94m🐳 sigil\x1b[0m" + sep +
		"\x1b[2m" +
		"\x1b[96mp\x1b[0m" + sep +
		"\x1b[92m🤖Opus\x1b[0m" + sep +
		"\x1b[95m🔖v1\x1b[0m" + sep +
		"\x1b[33mSES ▰▱▱▱▱▱▱▱▱▱ 10%\x1b[0m" + " \x1b[90m·\x1b[0m " +
		"\x1b[91m🔥 WK ▰▰▰▰▰▰▰▰▰▱ 90%\x1b[0m" +
		"\x1b[0m\n"
	if b.String() != want {
		t.Errorf("出力 = %q\nwant   %q", b.String(), want)
	}
}

func TestStatuslineGauge(t *testing.T) {
	// 段の数は四捨五入、50% 以上で ⚠️、80% 以上で 🔥（ホストの設定と同じ）。% の数字は切り捨て
	tests := []struct{ v, want string }{
		{"0", "SES ▱▱▱▱▱▱▱▱▱▱ 0%"},
		{"4.9", "SES ▱▱▱▱▱▱▱▱▱▱ 4%"},
		{"5", "SES ▰▱▱▱▱▱▱▱▱▱ 5%"},
		{"49.9", "SES ▰▰▰▰▰▱▱▱▱▱ 49%"},
		{"50", "⚠️ SES ▰▰▰▰▰▱▱▱▱▱ 50%"},
		{"79", "⚠️ SES ▰▰▰▰▰▰▰▰▱▱ 79%"},
		{"80", "🔥 SES ▰▰▰▰▰▰▰▰▱▱ 80%"},
		{"99.5", "🔥 SES ▰▰▰▰▰▰▰▰▰▰ 99%"},
		{"100", "🔥 SES ▰▰▰▰▰▰▰▰▰▰ 100%"},
	}
	for _, tt := range tests {
		got, _ := runStatusline(t, `{"rate_limits":{"five_hour":{"used_percentage":`+tt.v+`}}}`)
		if got != tt.want+"\n" {
			t.Errorf("%s: 出力 = %q, want %q", tt.v, got, tt.want+"\n")
		}
	}
}

func TestStatuslineNoRateLimits(t *testing.T) {
	// API キーで使うときや、最初の応答の前は rate_limits がない
	in := `{"model":{"display_name":"Opus 5.5"},"workspace":{"project_dir":"/workspace/proj"},"version":"2.1.337"}`
	got, _ := runStatusline(t, in)
	if want := "proj | 🤖Opus 5.5 | 🔖v2.1.337\n"; got != want {
		t.Errorf("出力 = %q, want %q", got, want)
	}
}

func TestStatuslineOneWindow(t *testing.T) {
	// 5 時間と週間は、片方だけないことがある
	in := `{"version":"1","rate_limits":{"seven_day":{"used_percentage":7}}}`
	got, _ := runStatusline(t, in)
	if want := "🔖v1 | WK ▰▱▱▱▱▱▱▱▱▱ 7%\n"; got != want {
		t.Errorf("出力 = %q, want %q", got, want)
	}
}

func TestStatuslineBadPercentage(t *testing.T) {
	// 0〜100 の数値でなければ出さない（分からないものは出さない）
	for _, v := range []string{`-1`, `100.1`, `"50"`, `null`, `true`, `{}`, `[50]`, `1e400`, `-1e400`} {
		in := `{"version":"1","rate_limits":{"five_hour":{"used_percentage":` + v + `}}}`
		got, code := runStatusline(t, in)
		if code != 0 {
			t.Errorf("%s: 終了コード = %d", v, code)
		}
		if got != "🔖v1\n" {
			t.Errorf("%s: 出力 = %q, want %q", v, got, "🔖v1\n")
		}
	}
}

func TestStatuslineKeepsOtherFieldsOnTypeMismatch(t *testing.T) {
	// 型の違う項目があっても、読めたほかの項目は出す（Claude Code の版が上がって型が変わったときなど）
	tests := []struct{ in, want string }{
		{`{"model":"x","version":"1"}`, "🔖v1\n"},
		{`{"version":2,"model":{"display_name":"Opus"}}`, "🤖Opus\n"},
		{`{"version":"2.2","model":{"display_name":"Opus"},"rate_limits":{"five_hour":{"used_percentage":1e400}}}`, "🤖Opus | 🔖v2.2\n"},
		{`{"rate_limits":[1],"version":"1"}`, "🔖v1\n"},
		{`{"workspace":{"project_dir":["a"]},"rate_limits":{"seven_day":{"used_percentage":3}}}`, "WK ▱▱▱▱▱▱▱▱▱▱ 3%\n"},
	}
	for _, tt := range tests {
		got, code := runStatusline(t, tt.in)
		if got != tt.want {
			t.Errorf("%s: 出力 = %q, want %q", tt.in, got, tt.want)
		}
		if code != 0 {
			t.Errorf("%s: 終了コード = %d", tt.in, code)
		}
	}
}

func TestStatuslineCleansValues(t *testing.T) {
	// 値は端末にそのまま出るので、制御文字と双方向の書式文字を取り除く
	in := `{
		"model": {"display_name": "Op\u001b]52;c;ZXZpbA==\u0007us\n2"},
		"workspace": {"project_dir": "/workspace/a\u001b[31mb\u202ec"},
		"version": "1\r\u009b2"
	}`
	var b strings.Builder
	statuslineSafe(strings.NewReader(in), &b)
	got := sgrRe.ReplaceAllString(b.String(), "")
	if want := badgePlain + "a[31mbc | 🤖Op]52;c;ZXZpbA=… | 🔖v12\n"; got != want {
		t.Errorf("出力 = %q, want %q", got, want)
	}
	// sigil-check が出す色の指定を除くと、制御文字は改行だけ
	for _, r := range strings.TrimSuffix(got, "\n") {
		if r < 0x20 || r == 0x7f || (r >= 0x80 && r < 0xa0) {
			t.Errorf("制御文字が残った: %q", got)
		}
	}
	// 値から作られた色の指定はない（出力の ESC はすべて sigil-check の固定の色）
	if n, m := strings.Count(b.String(), "\x1b"), len(sgrRe.FindAllString(b.String(), -1)); n != m {
		t.Errorf("色の指定ではない ESC がある: %q", b.String())
	}
}

func TestStatuslineLimitsLength(t *testing.T) {
	long := strings.Repeat("あ", 200)
	in := `{"model":{"display_name":"` + long + `"},"workspace":{"project_dir":"/workspace/` + long + `"},"version":"` + long + `"}`
	got, _ := runStatusline(t, in)
	parts := strings.Split(strings.TrimSuffix(got, "\n"), " | ")
	if len(parts) != 3 {
		t.Fatalf("出力 = %q", got)
	}
	// 上限 + …、それにアイコンと v の分
	for i, max := range []int{statusProjectMax + 1, statusModelMax + 2, statusVersionMax + 3} {
		if n := len([]rune(parts[i])); n > max {
			t.Errorf("%d 番目の長さ = %d, 上限 %d", i, n, max)
		}
	}
}

func TestStatuslineProjectName(t *testing.T) {
	tests := []struct{ dir, want string }{
		{"/workspace/proj", "proj\n"},
		{"/workspace/proj/", "proj\n"},
		{"/", ""},
		{"", ""},
		{".", ""},
		{"relative", "relative\n"},
	}
	for _, tt := range tests {
		got, _ := runStatusline(t, `{"workspace":{"project_dir":"`+tt.dir+`"}}`)
		if got != tt.want {
			t.Errorf("project_dir %q: 出力 = %q, want %q", tt.dir, got, tt.want)
		}
	}
}

func TestStatuslineBadInput(t *testing.T) {
	// 壊れた入力では何も出さない（ステータスラインが空になるだけ）。panic しない
	for _, in := range []string{"", "{}", "not json", "[]", `"str"`, `{"model":"x"}`, `{"rate_limits":[1]}`, `{"version":"1"`, `{"version":"1"} trailing`} {
		var b strings.Builder
		code := statuslineSafe(strings.NewReader(in), &b)
		if b.String() != "" {
			t.Errorf("%q: 出力 = %q, want 空", in, b.String())
		}
		if code != 0 {
			t.Errorf("%q: 終了コード = %d, want 0", in, code)
		}
	}
}

func TestStatuslineInputLimit(t *testing.T) {
	// 上限を超える入力は読み切らず、何も出さない
	in := `{"version":"1","pad":"` + strings.Repeat("x", statusInputMax) + `"}`
	got, _ := runStatusline(t, in)
	if got != "" {
		t.Errorf("上限を超えた入力で出力 = %q, want 空", got)
	}
}

func TestStatuslineSafeHidesPanic(t *testing.T) {
	var b strings.Builder
	code := statuslineSafe(panicReader{}, &b)
	if code != 1 {
		t.Errorf("panic のときの終了コード = %d, want 1", code)
	}
	if b.String() != "" {
		t.Errorf("panic のときに出力があった: %q", b.String())
	}
}

type panicReader struct{}

func (panicReader) Read([]byte) (int, error) { panic("SECRET") }
