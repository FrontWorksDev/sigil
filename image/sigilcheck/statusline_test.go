package main

import (
	"strings"
	"testing"
)

func runStatusline(t *testing.T, in string) (string, int) {
	t.Helper()
	var b strings.Builder
	code := statuslineSafe(strings.NewReader(in), &b)
	return b.String(), code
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
	want := "proj │ Opus 5.5 │ v2.1.337 │ 5h 23% │ 7d 41%\n"
	if got != want {
		t.Errorf("出力 = %q, want %q", got, want)
	}
	// 現在のディレクトリ（プロジェクトの中の相対パス）は出さない
	if strings.Contains(got, "sub") {
		t.Errorf("現在のディレクトリが出た: %q", got)
	}
}

func TestStatuslineNoRateLimits(t *testing.T) {
	// API キーで使うときや、最初の応答の前は rate_limits がない
	in := `{"model":{"display_name":"Opus 5.5"},"workspace":{"project_dir":"/workspace/proj"},"version":"2.1.337"}`
	got, _ := runStatusline(t, in)
	if want := "proj │ Opus 5.5 │ v2.1.337\n"; got != want {
		t.Errorf("出力 = %q, want %q", got, want)
	}
}

func TestStatuslineOneWindow(t *testing.T) {
	// 5 時間と週間は、片方だけないことがある
	in := `{"version":"1","rate_limits":{"seven_day":{"used_percentage":7}}}`
	got, _ := runStatusline(t, in)
	if want := "v1 │ 7d 7%\n"; got != want {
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
		if got != "v1\n" {
			t.Errorf("%s: 出力 = %q, want %q", v, got, "v1\n")
		}
	}
}

func TestStatuslineEdgePercentage(t *testing.T) {
	in := `{"rate_limits":{"five_hour":{"used_percentage":0},"seven_day":{"used_percentage":100}}}`
	got, _ := runStatusline(t, in)
	if want := "5h 0% │ 7d 100%\n"; got != want {
		t.Errorf("出力 = %q, want %q", got, want)
	}
}

func TestStatuslinePercentageFloor(t *testing.T) {
	// 切り捨てる。本当に上限に達するまで 100% を出さない（99.5 を 100% と見せない）
	tests := []struct{ v, want string }{
		{"99.5", "5h 99%\n"},
		{"99.99", "5h 99%\n"},
		{"24.5", "5h 24%\n"},
		{"0.5", "5h 0%\n"},
		{"7", "5h 7%\n"},
	}
	for _, tt := range tests {
		got, _ := runStatusline(t, `{"rate_limits":{"five_hour":{"used_percentage":`+tt.v+`}}}`)
		if got != tt.want {
			t.Errorf("%s: 出力 = %q, want %q", tt.v, got, tt.want)
		}
	}
}

func TestStatuslineKeepsOtherFieldsOnTypeMismatch(t *testing.T) {
	// 型の違う項目があっても、読めたほかの項目は出す（Claude Code の版が上がって型が変わったときなど）
	tests := []struct{ in, want string }{
		{`{"model":"x","version":"1"}`, "v1\n"},
		{`{"version":2,"model":{"display_name":"Opus"}}`, "Opus\n"},
		{`{"version":"2.2","model":{"display_name":"Opus"},"rate_limits":{"five_hour":{"used_percentage":1e400}}}`, "Opus │ v2.2\n"},
		{`{"rate_limits":[1],"version":"1"}`, "v1\n"},
		{`{"workspace":{"project_dir":["a"]},"rate_limits":{"seven_day":{"used_percentage":3}}}`, "7d 3%\n"},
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
		"workspace": {"project_dir": "/workspace/a\u001b[31mb‮c"},
		"version": "1\r\u009b2"
	}`
	got, _ := runStatusline(t, in)
	if want := "a[31mbc │ Op]52;c;ZXZpbA==us2 │ v12\n"; got != want {
		t.Errorf("出力 = %q, want %q", got, want)
	}
	for _, r := range strings.TrimSuffix(got, "\n") {
		if r < 0x20 || r == 0x7f || (r >= 0x80 && r < 0xa0) {
			t.Errorf("制御文字が残った: %q", got)
		}
	}
}

func TestStatuslineLimitsLength(t *testing.T) {
	long := strings.Repeat("あ", 200)
	in := `{"model":{"display_name":"` + long + `"},"workspace":{"project_dir":"/workspace/` + long + `"},"version":"` + long + `"}`
	got, _ := runStatusline(t, in)
	parts := strings.Split(strings.TrimSuffix(got, "\n"), " │ ")
	if len(parts) != 3 {
		t.Fatalf("出力 = %q", got)
	}
	for i, max := range []int{statusProjectMax, statusModelMax, statusVersionMax + 1} {
		if n := len([]rune(parts[i])); n > max+1 {
			t.Errorf("%d 番目の長さ = %d, 上限 %d（…を含めて %d）", i, n, max, max+1)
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
	for _, in := range []string{"", "not json", "[]", `"str"`, `{"model":"x"}`, `{"rate_limits":[1]}`, `{"version":"1"`, `{"version":"1"} trailing`} {
		got, code := runStatusline(t, in)
		if got != "" {
			t.Errorf("%q: 出力 = %q, want 空", in, got)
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
