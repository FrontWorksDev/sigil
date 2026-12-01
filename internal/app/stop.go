package app

import (
	"github.com/FrontWorksDev/sigil/internal/docker"
	"github.com/FrontWorksDev/sigil/internal/project"
)

func stop(d Deps, client docker.Client, p project.Project) error {
	st, _, err := client.Inspect(p.ContainerName)
	if err != nil {
		return lore("領域の様子を確かめられません", err)
	}
	if st == docker.Missing {
		info(d, "領域 %s はありません", p.ContainerName)
	} else {
		if err := client.Remove(p.ContainerName); err != nil {
			return loref("領域を解除できませんでした", "%s を削除できませんでした: %w", p.ContainerName, err)
		}
		info(d, "領域 %s を解除しました", p.ContainerName)
	}
	// プロジェクトごとのボリュームは消さない（間違えて stop しても、キャッシュやインストールしたものが消えないように）。
	// 残っていれば消し方を知らせる。確かめられなくても、stop の目的は果たしているので黙る
	if hasProjectVolumes(client, p) {
		info(d, "領域の残響は残しています。消すときは sigil purge")
	}
	return nil
}

// hasProjectVolumes は、sigil purge で消せるボリューム（名前とラベルの両方が合うもの）があるかを返す。
// 確かめられなければ false。名前だけで判断すると、purge が消さないものでも purge を勧めてしまう。
func hasProjectVolumes(client docker.Client, p project.Project) bool {
	for _, v := range docker.ProjectVolumes(p.ContainerName) {
		if o, err := ownVolume(client, v.Name, p.Root); err == nil && o == volMine {
			return true
		}
	}
	return false
}
