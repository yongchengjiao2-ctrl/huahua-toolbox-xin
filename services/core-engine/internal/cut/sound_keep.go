package cut

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"time"
)

// 草稿在生成途中被删掉：已经下单的照常做完，声音存进本机库固定的「生成的声音」文件夹，按类分开放。
// 放在剪辑自己的数据目录里，没绑定本机库、绑定的是只读共享盘、以后换绑，都找得到。

const keptFolder = "生成的声音"

func (e *Engine) keptDir() string { return filepath.Join(e.DataDir, keptFolder) }

var errSoundCanceled = soundErr("canceled", "草稿已删除，没有提交，也没有扣积分")

// keptEntries 直接按文件列出来，新的在前。文件被用户拿走、改名都不会出错。
func (m *MusicLib) keptEntries() []personalEntry {
	type found struct {
		personalEntry
		mod time.Time
	}
	var list []found
	root := m.e.keptDir()
	_ = filepath.WalkDir(root, func(file string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !audioExts[strings.ToLower(filepath.Ext(file))] {
			return nil
		}
		fi, err := d.Info()
		if err != nil || musicLink(fi) || !fi.Mode().IsRegular() {
			return nil
		}
		rel, _ := filepath.Rel(root, file)
		folder := filepath.ToSlash(filepath.Join(keptFolder, filepath.Dir(rel)))
		kind := "音效"
		if filepath.Base(filepath.Dir(file)) == soundTitles["music"] {
			kind = "音乐"
		}
		tags := autoSFXTags(rel)
		item := MusicItem{ID: "local_" + cacheKey(file), Name: strings.TrimSuffix(d.Name(), filepath.Ext(file)), Category: folder, Kind: kind, Tags: tags, Source: "library"}
		if n := fi.Size() - 44; n > 0 && strings.EqualFold(filepath.Ext(file), ".wav") {
			item.DurationSec = float64(n) / (soundRate * 4)
		}
		list = append(list, found{personalEntry{item, file, strings.ToLower(folder + " " + rel + " " + strings.Join(tags, " ")), root}, fi.ModTime()})
		return nil
	})
	sort.SliceStable(list, func(i, j int) bool { return list[i].mod.After(list[j].mod) })
	out := make([]personalEntry, len(list))
	for i, x := range list {
		out[i] = x.personalEntry
	}
	return out
}

// keptFor 本机库页面总是列出；自动配音效、外接工具按关键词找时，要提到「生成的声音」才列，免得整条音轨被当成单个音效。
func (m *MusicLib) keptFor(query, kind string) []personalEntry {
	if kind == "local" || strings.Contains(query, keptFolder) {
		return m.keptEntries()
	}
	return nil
}

func keptName(project string, at time.Time, job string) string {
	name := []rune(safeName(project))
	return fmt.Sprintf("%s %s %s.wav", string(name[:min(len(name), 40)]), at.Format("01-02 15-04"), job[max(0, len(job)-6):])
}

// stepKeep 草稿没了，把做好的声音存进本机库。文件名由任务决定，中途退出再来一遍也只有一份。
func (s *SoundStudio) stepKeep(j *soundJob) error {
	now := s.snap(j)
	s.progress(j, soundWrite, 90, false)
	name := ""
	if b, err := os.ReadFile(filepath.Join(s.dir(j.JobID), "project.json")); err == nil {
		name = restore(b).Name
	}
	kept := map[string]string{}
	for _, t := range now.Remote {
		src := s.downloadPath(j, t.Kind)
		dst := filepath.Join(s.e.keptDir(), soundTitles[t.Kind], keptName(name, now.CreatedAt, now.JobID))
		if _, err := os.Stat(src); err != nil {
			if _, err := os.Stat(dst); err == nil { // 上次已经存好
				kept[t.Kind] = "local_" + cacheKey(dst)
				continue
			}
			if now.Acked {
				return soundErr("audio_lost", "下载的声音不见了，请到积分明细核对")
			}
			return s.save(j, func() { j.Phase = phaseFetch })
		}
		if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
			return err
		}
		if err := s.e.normalizeSound(s.ctx, src, dst, now.DurationUs); err != nil {
			if s.ctx.Err() != nil || diskFull(err) {
				return err
			}
			return soundErr("bad_audio", "声音文件打不开，请到积分明细核对")
		}
		kept[t.Kind] = "local_" + cacheKey(dst)
	}
	s.ack(j)
	if err := s.save(j, func() {
		j.Kept, j.SavedTo, j.Loaded, j.Clips = kept, keptFolder, nil, nil
		j.Step, j.Phase, j.Percent, j.Paused, j.Estimated, j.Error = soundDone, phaseEnd, 100, false, false, nil
		j.Note = "草稿已删除，声音已存进本机库的「" + keptFolder + "」"
		if now.Partial {
			j.Step = soundPartial
			j.Note += "；" + partialNote
		}
	}); err != nil {
		return err
	}
	s.dropOrphan(now.ProjectID, now.DesignID)
	s.refreshBalance(j)
	return nil
}

// dropOrphan 删草稿时正好在写素材，会在原处又留下一个只有声音的空目录。
func (s *SoundStudio) dropOrphan(project, design string) {
	s.e.mu.Lock()
	defer s.e.mu.Unlock()
	if _, err := os.Stat(s.e.projectPath(project)); s.e.projects[project] != nil || !errors.Is(err, os.ErrNotExist) {
		return
	}
	dir := s.e.ProjectDir(project)
	_ = os.RemoveAll(filepath.Join(dir, "sound", design))
	_ = os.Remove(filepath.Join(dir, "sound")) // 里面还有别的就删不掉，正好
	_ = os.Remove(dir)
}

// SoundLeft 删草稿时要告诉用户的话。没有要说的，Text 为空。
type SoundLeft struct {
	Text   string `json:"text"`
	Micros int64  `json:"micros"` // 还会扣的积分，按确认时冻结的最多数
}

// Left 这个草稿还有没有没做完、没放好的声音。before 为真是删除前：还在准备的也按会扣的算，不往少里说。
func (s *SoundStudio) Left(project string, before bool) SoundLeft {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out SoundLeft
	making, ready := 0, 0
	for _, j := range s.jobs {
		if j.ProjectID != project {
			continue
		}
		switch j.Phase {
		case phaseRead, phaseSubmit:
			if before || j.SentOnce {
				making++
				out.Micros += j.PayableMicros
			}
		case phaseRemote:
			making++
			out.Micros += j.PayableMicros
		case phaseFetch, phaseMix, phaseWrite, phasePlace:
			ready++
		}
	}
	if making > 0 {
		out.Text = fmt.Sprintf("有声音正在生成，仍会扣 %s 积分，完成后存进本机库的「%s」", points(out.Micros), keptFolder)
	} else if ready > 0 {
		out.Text = fmt.Sprintf("有做好的声音还没放进时间线，会存进本机库的「%s」", keptFolder)
	}
	return out
}

func points(micros int64) string {
	return strings.TrimSuffix(strings.TrimRight(fmt.Sprintf("%.6f", float64((micros+9_999)/10_000)/100), "0"), ".")
}

func (l SoundLeft) reply() map[string]any {
	out := map[string]any{"ok": true}
	if l.Text != "" {
		out["note"], out["soundMicros"] = l.Text, l.Micros
	}
	return out
}

// lostKinds 说明用的名字，按固定顺序。
func kindTitles(kinds []string) string {
	kinds = slices.Compact(slices.Sorted(slices.Values(kinds)))
	slices.SortStableFunc(kinds, func(a, b string) int { return soundRank(a) - soundRank(b) })
	var out []string
	for _, k := range kinds {
		out = append(out, "「"+soundTitles[k]+"」")
	}
	return strings.Join(out, "、")
}
