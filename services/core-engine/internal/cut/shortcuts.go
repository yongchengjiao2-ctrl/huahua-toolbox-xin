package cut

import "encoding/json"

// Shortcuts 用户改过的快捷键：操作编号 → 按键，空字符串 = 不设快捷键。
// 引擎只负责保存；编号和按键认不认得由界面判断，认不出的按默认键处理。
type Shortcuts map[string]string

const maxShortcuts = 300

// UnmarshalJSON 从不报错：格式不对的条目丢掉，其余照用，不能因为快捷键让整份设置读不出来。
func (s *Shortcuts) UnmarshalJSON(b []byte) error {
	*s = nil
	var raw map[string]json.RawMessage
	if json.Unmarshal(b, &raw) != nil {
		return nil
	}
	for id, v := range raw {
		var key *string
		if id == "" || len(id) > 64 || json.Unmarshal(v, &key) != nil || key == nil || len(*key) > 64 || len(*s) >= maxShortcuts {
			continue
		}
		if *s == nil {
			*s = Shortcuts{}
		}
		(*s)[id] = *key
	}
	return nil
}
