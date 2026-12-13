package assethub

// legacyAssetSeedCounts 旧版本内置示范素材预置的虚构计数（下载、导入、点赞）。
var legacyAssetSeedCounts = map[string][3]int{
	"builtin_asset_img_char_linqingwan": {94, 216, 128},
	"builtin_asset_img_scene_cyberrain": {72, 164, 96},
	"builtin_asset_voice_narrator_warm": {118, 242, 154},
	"builtin_asset_voice_sfx_suspense":  {83, 147, 89},
}

// resetLegacySeedCounts 只执行一次：内置素材的下载/导入数减去预置值，点赞数按真实点赞人数重算。
func (s *Service) resetLegacySeedCounts() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.countsReset {
		return
	}
	for id, a := range s.assets {
		if a == nil || !a.BuiltIn {
			continue
		}
		if b, ok := legacyAssetSeedCounts[id]; ok {
			a.Downloads = nonNegative(a.Downloads - b[0])
			a.ImportsCount = nonNegative(a.ImportsCount - b[1])
		}
		likes := 0
		for _, on := range s.likesByAsset[id] {
			if on {
				likes++
			}
		}
		a.Likes = likes
	}
	s.countsReset = true
	_ = s.persistLocked()
}

func nonNegative(v int) int {
	if v < 0 {
		return 0
	}
	return v
}
