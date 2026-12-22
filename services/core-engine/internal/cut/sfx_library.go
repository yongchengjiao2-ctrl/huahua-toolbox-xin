package cut

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"huahua-toolbox/core-engine/internal/creation"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

type sfxNote struct {
	Description string   `json:"description,omitempty"`
	Tags        []string `json:"tags"`
	SyncUs      int64    `json:"syncUs"`
}

// Entries are scoped to the local library. Never modify the toolbox index or send
// filenames to an external service for autocomplete.
var soundNames = [][]string{
	{"关门", "重关", "摔门", "门砰", "door slam", "door_close", "doorclose"},
	{"开门", "推门", "door open", "door_open", "dooropen", "opens the door", "open the door", "opened the door"},
	{"木门", "wooden door", "wood_door", "wooddoor"},
	{"脚步", "走路", "跑步", "足音", "footstep", "walking", "foot_step", "running", "walks away", "walks in", "steps forward"},
	{"转场", "呼啸", "掠过", "嗖", "whoosh", "swoosh"},
	{"雨声", "下雨", "暴雨", "雨滴", "rain"},
	{"雷声", "打雷", "雷鸣", "thunder"},
	{"风声", "刮风", "寒风", "wind"},
	{"玻璃破碎", "碎玻璃", "glass break", "glass_shatter"},
	{"敲门", "叩门", "knock"},
	{"心跳", "心脏跳动", "heartbeat"},
	{"铃声", "来电", "ringtone"},
	{"汽车", "车辆", "引擎", "car_engine"},
	{"金属", "铁门", "metal"},
	{"鸟鸣", "鸟叫", "bird"},
	{"水声", "流水", "water"},
	{"键盘", "打字", "typing", "keyboard"},
	{"掌声", "鼓掌", "applause"},
	{"布料", "衣物", "衣服摩擦", "cloth"},
	{"笑声", "大笑", "laugh"},
	{"打斗", "出拳", "拳击", "击打", "挥拳", "打架", "踢击", "punch", "fight", "kick"},
	{"刀剑", "拔剑", "挥剑", "挥刀", "拔刀", "剑鸣", "sword"},
	{"撞击", "碰撞", "摔倒", "撞墙", "重击", "冲击", "impact", "crash"},
	{"碎裂", "破碎", "碎裂声", "摔碎", "shatter"},
	{"呼吸", "喘息", "喘气", "急促呼吸", "breathing", "gasp"},
	{"闪现", "瞬移", "魔法", "能量", "施法", "magic"},
}

func containsSound(text string, group []string) bool {
	for _, x := range group {
		if strings.Contains(text, x) {
			return true
		}
	}
	return false
}
func autoSFXTags(text string) []string {
	var tags []string
	text = strings.ToLower(text)
	for _, g := range soundNames {
		if containsSound(text, g) {
			tags = append(tags, g[0])
		}
	}
	return tags
}

// Toolbox IDs are ordinal positions (idx_00001), so a rescan can assign
// them to a different file. Use stable library metadata, never the row ID.
func sfxNoteKey(it *creation.AudioLibraryItem) string {
	name := it.RelativePath
	if name == "" {
		name = it.FullPath
	}
	if name == "" {
		name = it.Folder + "/" + it.Name
	}
	return fmt.Sprintf("%x", sha256.Sum256([]byte(fmt.Sprintf("%s\x00%s\x00%.3f\x00%s", it.SourceRoot, filepath.ToSlash(name), it.DurationSeconds, it.WaveformData))))
}
func sfxMatch(query string, notes map[string]sfxNote) func(*creation.AudioLibraryItem, string) bool {
	type term struct {
		exclude bool
		group   []string
	}
	var terms []term
	for _, q := range strings.Fields(strings.ToLower(query)) {
		neg := strings.HasPrefix(q, "/")
		q = strings.TrimPrefix(q, "/")
		if q == "" {
			continue
		}
		group := []string{q}
		for _, g := range soundNames {
			for _, x := range g {
				if q == x {
					group = g
				}
			}
		}
		terms = append(terms, term{neg, group})
	}
	return func(it *creation.AudioLibraryItem, blob string) bool {
		if len(terms) == 0 {
			return true
		}
		if len(notes) > 0 {
			if n, ok := notes[sfxNoteKey(it)]; ok {
				blob += " " + strings.ToLower(strings.Join(n.Tags, " ")+" "+n.Description)
			}
		}
		for _, t := range terms {
			if containsSound(blob, t.group) == t.exclude {
				return false
			}
		}
		return true
	}
}

func (m *MusicLib) noteFile() string { return filepath.Join(m.e.DataDir, "sfx-notes-v1.json") }
func (m *MusicLib) loadNotesLocked() error {
	if m.notes != nil {
		return nil
	}
	data, err := os.ReadFile(m.noteFile())
	var notes map[string]sfxNote
	if err == nil {
		if json.Unmarshal(data, &notes) != nil || notes == nil {
			return errors.New("音效标注文件损坏，已保留原文件")
		}
	} else if !os.IsNotExist(err) {
		return err
	}
	if notes == nil {
		notes = map[string]sfxNote{}
	}
	m.notes = notes
	return nil
}

// Immutable snapshots keep disk writes outside the library search lock.
func (m *MusicLib) sfxNotes() (map[string]sfxNote, error) {
	m.tagsMu.Lock()
	defer m.tagsMu.Unlock()
	err := m.loadNotesLocked()
	if err != nil {
		return nil, err
	}
	// An optional read-only team snapshot never grants access to media: only
	// entries matched against the current local index can appear in the UI.
	if m.teamNotes == nil {
		m.teamNotes = map[string]sfxNote{}
		if file := os.Getenv("HUAHUA_CUT_SFX_SHARED_NOTES"); file != "" {
			if data, e := os.ReadFile(file); e == nil && len(data) <= 16<<20 {
				var n map[string]sfxNote
				if json.Unmarshal(data, &n) == nil && n != nil {
					m.teamNotes = n
				}
			}
		}
	}
	if len(m.teamNotes) == 0 {
		return m.notes, nil
	}
	both := make(map[string]sfxNote, len(m.teamNotes)+len(m.notes))
	for k, v := range m.teamNotes {
		both[k] = v
	}
	for k, v := range m.notes {
		both[k] = v
	}
	return both, nil
}
func (m *MusicLib) setNote(id string, n sfxNote) error {
	noteLock.Lock()
	defer noteLock.Unlock()
	return m.updateNote(id, n, true)
}
func (m *MusicLib) updateNote(id string, n sfxNote, preserveDescription bool) error {
	m.init()
	if (m.lib == nil && !strings.HasPrefix(id, "local_")) || id == "" || len(n.Tags) > 24 || n.SyncUs < 0 {
		return errors.New("音效标注无效")
	}
	seen := map[string]bool{}
	var tags []string
	for _, tag := range n.Tags {
		tag = strings.TrimSpace(tag)
		if len([]rune(tag)) > 32 {
			return errors.New("每个标签最多 32 字")
		}
		if tag != "" && !seen[tag] {
			seen[tag] = true
			tags = append(tags, tag)
		}
	}
	n.Tags = tags
	key := id
	if strings.HasPrefix(id, "local_") {
		if _, err := m.localPath(id, "", "音效"); err != nil {
			return err
		}
	} else {
		pg := m.lib.QueryAudioLibraryPaged(creation.AudioQueryOptions{Kind: "音效", PageSize: 1, Match: func(it *creation.AudioLibraryItem, _ string) bool { return it.ID == id }})
		if len(pg.Items) == 0 {
			return errors.New("音效不存在或已移除")
		}
		if d := pg.Items[0].DurationSeconds; d > 0 && n.SyncUs >= int64(d*1e6) {
			return errors.New("同步点超出音效时长")
		}
		key = sfxNoteKey(&pg.Items[0])
	}
	m.tagsMu.Lock()
	defer m.tagsMu.Unlock()
	if err := m.loadNotesLocked(); err != nil {
		return err
	}
	next := make(map[string]sfxNote, len(m.notes)+1)
	for key, v := range m.notes {
		next[key] = v
	}
	if preserveDescription {
		n.Description = next[key].Description
	}
	next[key] = n
	tmp, err := os.CreateTemp(m.e.DataDir, "sfx-notes-*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	err = json.NewEncoder(tmp).Encode(next)
	if err == nil {
		err = tmp.Sync()
	}
	closeErr := tmp.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	if err = os.Rename(tmp.Name(), m.noteFile()); err != nil {
		return err
	}
	m.notes = next
	return nil
}

type soundEvent struct {
	EventID  string `json:"eventId"`
	TargetUs int64  `json:"targetUs"`
	Query    string `json:"query"`
	Reason   string `json:"reason"`
}

// Reuse previously authorized analysis only. A request for suggestions must not
// start billable inference, transfer media or write clips.
func (e *Engine) soundPlan(p *Project) []soundEvent {
	events := []soundEvent{}
	seen := map[string]bool{}
	add := func(at int64, q, reason string) {
		key := fmt.Sprintf("%s|%d|%s", p.ID, at, q)
		if at < 0 || seen[key] || q == "" {
			return
		}
		seen[key] = true
		events = append(events, soundEvent{fmt.Sprintf("snd_%x", sha256.Sum256([]byte(key)))[:24], at, q, reason})
	}
	for _, m := range p.Markers {
		if strings.HasPrefix(m.Label, "音效：") || strings.HasPrefix(m.Label, "音效:") {
			add(m.AtUs, strings.TrimSpace(strings.TrimPrefix(strings.TrimPrefix(m.Label, "音效："), "音效:")), "手动标记")
		}
	}
	cache := map[string]*MediaAnalysis{}
	for _, tr := range p.Tracks {
		if tr.Hidden || tr.Kind == TrackAudio {
			continue
		}
		for _, c := range tr.Clips {
			if c.Kind == "caption" || c.Kind == "text" {
				for _, q := range autoSFXTags(c.Text) {
					add(c.StartUs, q, "字幕关键词 · 待确认")
				}
				continue
			}
			if c.Kind != "video" && c.Kind != "image" {
				continue
			}
			if c.Transition != nil && c.StartUs > 0 {
				add(c.StartUs, "转场", "画面转场")
			}
			if c.Reversed || c.Ramp != nil {
				continue
			}
			speed := c.Speed
			if speed <= 0 {
				speed = 1
			}
			if _, ok := cache[c.MediaID]; !ok {
				cache[c.MediaID] = e.analysisOf(p.ID, c.MediaID)
			}
			if a := cache[c.MediaID]; a != nil {
				for _, sh := range a.Shots {
					if sh.OutUs <= c.InUs {
						continue
					}
					offset := int64(math.Round(float64(max(c.InUs, sh.InUs)-c.InUs) / speed))
					if offset >= c.DurationUs {
						continue
					}
					for _, q := range autoSFXTags(sh.Desc + " " + strings.Join(sh.Tags, " ")) {
						add(c.StartUs+offset, q, "已有镜头分析 · 待确认")
					}
				}
			}
		}
	}
	sort.SliceStable(events, func(i, j int) bool { return events[i].TargetUs < events[j].TargetUs })
	return events
}
func (s *Server) registerSFXLibrary(api func(string, http.HandlerFunc)) {
	api("POST /api/cut/sfx/tags", func(w http.ResponseWriter, r *http.Request) {
		var a struct {
			ID     string
			Tags   []string
			SyncUs int64
		}
		if !readJSON(w, r, &a) {
			return
		}
		err := s.E.Music.setNote(a.ID, sfxNote{Tags: a.Tags, SyncUs: a.SyncUs})
		reply(w, map[string]bool{"ok": err == nil}, err)
	})
	api("GET /api/cut/sfx/plan", func(w http.ResponseWriter, r *http.Request) {
		p, err := s.E.GetProject(r.URL.Query().Get("projectId"))
		if err != nil {
			fail(w, 404, err)
			return
		}
		writeJSON(w, 200, map[string]any{"rev": p.Rev, "events": s.E.soundPlan(p)})
	})
}
