package ui

import (
	"fmt"
	"io"
	"strings"
)

// ContractView は、.sigil / .env の承認の画面に出す内容。
// Refs は、.env の名前と、値を読み込む参照先（値そのものは渡さない）。
type ContractView struct {
	Files []string
	Envs  []string
	Ports []string
	Refs  []ContractRef
	// Mounts は、読み取り専用でマウントするフォルダ（20 章）。
	Mounts []ContractMount
}

// ContractMount は、承認の画面に出す ro の 1 行。Host は解決したホスト側のパス。
// .sigil に書かれた文字列ではなく、実際にマウントする場所を見せる（シンボリックリンクで別の場所を指させないため）。
type ContractMount struct {
	Host, Container string
}

func (m ContractMount) text() string {
	return EscapeLine(m.Host) + " → " + EscapeLine(m.Container)
}

// ContractRef は、承認の画面に出す .env の 1 行。
// Source は提供元（"1Password" / "キーチェーン"）。Ref が空なら .env に直接書かれた値。
// Overridden は、全体の secrets.env に同じ名前があり、この組は使われないこと。
// 承認の対象には含めるが、実際には使わないので、そのことが分かるように添える。
type ContractRef struct {
	Name, Ref, Source string
	Overridden        bool
}

const (
	contractPrompt = "sigil: この契約を結ぶ（この設定で承認する）なら y を入力してください [y/N] "
	directValue    = "（.env に直接書かれた値）"
	// refsMeans は、禁書庫の見出しに添える実際の意味。
	refsMeans = ".env で、1Password・キーチェーンから値を読み込む名前と参照先"
	// overriddenNote は、全体の設定に負けて使われない組に添える注記。色だけで伝えないよう、文字で出す。
	overriddenNote = "全体の設定が優先されるため使わない"
	// sourceW は、提供元の列の幅（「キーチェーン」の全角 6 文字）。参照先の列をそろえるため。
	sourceW = 12
	// mountsNote は、写本の中も読めることの注意。.sigil の内容を混ぜない固定の文にする（画面を偽装させないため）。
	mountsNote = "写本の中の .env なども、コンテナから読めます。"
	// portsNote は、公開したポートには、ほかのプロジェクトの領域からも届くことの注意（26 章）。
	// プロジェクトごとのネットワークに分けても、公開したポートは docker と Docker Desktop の仕組みで
	// どのコンテナからも届き、sigil では塞げない。承認するときに知ってもらうため、固定の文で出す。
	portsNote = "門は、ほかのプロジェクトの領域からも届きます。認証のないサービスは、使うときだけ開いてください。"
)

// refText は、参照先の表示（空なら直接書かれた値であることを示す）。
func (r ContractRef) refText() string {
	if r.Ref == "" {
		return directValue
	}
	return r.Ref
}

// ContractScreen は、承認の画面を出す。
//
// セキュリティ上の判断をしてもらう画面なので、演出より読みやすさを優先する（16 章）。
// Plain は飾りのない文面にし、TestContractScreenPlainGolden で 1 文字単位で固定する（スクリプトや
// 記憶に頼る人のため、変えるときは意図して変える）。#25 で提供元の列と、使わない組の注記を足した。
// それ以外は、枠と、区分ごとの印・色で飾る。どちらも、用語には実際の意味を添える。
func (u *UI) ContractScreen(v ContractView) {
	files := strings.Join(v.Files, " と ")
	if u.mode == Plain {
		u.contractPlain(v, files)
	} else {
		u.contractBox(v, files)
	}
	io.WriteString(u.w, contractPrompt)
}

// changed は、確認する理由の文を返す。写本があるときは、ファイルが同じでも、ro のフォルダの場所
// （シンボリックリンクの向き）が変わっただけで聞き直すので、そのことも書く。ファイルが変わったとだけ書くと、
// 差し替えに気づけないため。
func (v ContractView) changed(files string) string {
	if len(v.Mounts) > 0 {
		return files + " の内容か、写本の場所が、新しいか前回の承認から変わっています。"
	}
	return files + " の内容が新しいか、前回の承認から変わっています。"
}

func (u *UI) contractPlain(v ContractView, files string) {
	out := u.w
	fmt.Fprintf(out, "sigil: 契約の確認 ── %s\n", v.changed(files))
	fmt.Fprintln(out, "     このプロジェクトの領域（コンテナ）に、次のものを渡します:")
	for _, e := range v.Envs {
		fmt.Fprintf(out, "       持ち込むもの（ホストの環境変数）  %s\n", e)
	}
	for _, p := range v.Ports {
		fmt.Fprintf(out, "       門（ポート）                      %s\n", p)
	}
	for _, m := range v.Mounts {
		fmt.Fprintf(out, "       写本（読み取り専用のフォルダ）    %s\n", m.text())
	}
	if len(v.Envs) == 0 && len(v.Ports) == 0 && len(v.Mounts) == 0 {
		fmt.Fprintln(out, "       （なし）")
	}
	if len(v.Ports) > 0 {
		fmt.Fprintln(out, "     "+portsNote)
	}
	if len(v.Mounts) > 0 {
		fmt.Fprintln(out, "     "+mountsNote)
	}
	if len(v.Refs) > 0 {
		fmt.Fprintf(out, "     禁書庫から召喚するもの（%s）:\n", refsMeans)
		for _, r := range v.Refs {
			line := fmt.Sprintf("       %-24s %s %s", r.Name, pad(r.Source, sourceW), r.refText())
			if r.Overridden {
				line += "  （" + overriddenNote + "）"
			}
			fmt.Fprintln(out, line)
		}
	}
	fmt.Fprintln(out, "     このほか、全体設定（~/.config/sigil/config）の分も渡されます。")
}

// contractBox は、枠で囲んだ承認の画面。用語と意味を 2 列にそろえ、その下に実際の値を並べる。
func (u *UI) contractBox(v ContractView, files string) {
	type group struct {
		mark  string
		color int
		term  string
		means string
		rows  []string
	}
	var groups []group
	if len(v.Envs) > 0 {
		groups = append(groups, group{"◆", yellow, "持ち込むもの", "ホストの環境変数", v.Envs})
	}
	if len(v.Ports) > 0 {
		groups = append(groups, group{"◈", cyan, "門", "ポート", v.Ports})
	}
	if len(v.Mounts) > 0 {
		var rows []string
		for _, m := range v.Mounts {
			// 1 行に収まらないときは、マウント先を次の行に回す（参照と同じ。切らない）
			row := m.text()
			if u.cols > 0 && Width(row) > u.avail(7)-6 {
				row = EscapeLine(m.Host) + "\n→ " + EscapeLine(m.Container)
			}
			rows = append(rows, row)
		}
		groups = append(groups, group{"▣", green, "写本", "読み取り専用のフォルダ", rows})
	}
	if len(v.Refs) > 0 {
		var rows []string
		for _, r := range v.Refs {
			// 名前と参照先が 1 行に収まらないときは、提供元と参照先を次の行に回す（切らない）
			// 区切りの "\n" と紛れないよう、先に EscapeLine をかける
			name, src := EscapeLine(r.Name), pad(EscapeLine(r.Source), sourceW)+" "+EscapeLine(r.refText())
			row := fmt.Sprintf("%-24s %s", name, src)
			if u.cols > 0 && Width(row) > u.avail(7)-6 {
				row = name + "\n" + src
			}
			// 使われない組は、色を付けられない画面（Mono）でも分かるよう、注記を次の行に添える
			if r.Overridden {
				row += "\n（" + overriddenNote + "）"
			}
			rows = append(rows, row)
		}
		groups = append(groups, group{"✦", purple, "禁書庫", refsMeans, rows})
	}

	termW := 0
	for _, g := range groups {
		termW = max(termW, Width(g.term))
	}

	// 承認の画面なので、内容は切り詰めず、枠の幅で折り返す（参照の末尾の item / field が見えなくなると困る）
	w := u.avail(7)
	same := func(s string) string { return s }
	lines := wrapItem(u.fg(purple, "⟡")+" ", "  ", "契約の確認", w, u.bold)
	lines = append(lines, wrapItem("", "", v.changed(EscapeLine(files)), w, u.dim)...)
	lines = append(lines, "")
	lines = append(lines, wrapItem("", "", "このプロジェクトの領域（コンテナ）に、次のものを渡します:", w, same)...)
	if len(groups) == 0 {
		lines = append(lines, wrapItem("  ", "  ", "（なし）", w, u.dim)...)
	}
	for _, g := range groups {
		head := "  " + u.fg(g.color, g.mark) + " " + u.bold(g.term) + spaces(termW-Width(g.term)) + "  "
		lines = append(lines, wrapItem(head, spaces(Width(head)+2), g.means, w, u.dim)...)
		for _, r := range g.rows {
			// 参照を次の行に回した項目（"\n" 入り）は、2 行目を深く字下げする
			for k, part := range strings.Split(r, "\n") {
				first := "      "
				if k > 0 {
					first = "        "
				}
				lines = append(lines, wrapItem(first, "        ", EscapeLine(part), w, same)...)
			}
		}
	}
	if len(v.Ports) > 0 {
		lines = append(lines, wrapItem("  ", "  ", portsNote, w, u.dim)...)
	}
	if len(v.Mounts) > 0 {
		lines = append(lines, wrapItem("  ", "  ", mountsNote, w, u.dim)...)
	}
	lines = append(lines, "")
	lines = append(lines, wrapItem("", "", "このほか、全体設定（~/.config/sigil/config）の分も渡されます。", w, u.dim)...)
	u.Box(lines...)
}
