package cutjob

import (
	"encoding/json"
	"errors"
)

// FilmOptions 是站长给一键成片定的默认开关。缺的字段一律按开处理，
// 这样旧数据、旧服务器和新剪辑端放在一起也不会少做步骤。
type FilmOptions struct {
	Enabled   bool `json:"enabled"`   // 是否上架
	Dedupe    bool `json:"dedupe"`    // 去重
	Bilingual bool `json:"bilingual"` // 双语字幕
	Music     bool `json:"music"`
	Sfx       bool `json:"sfx"`
	Grade     bool `json:"grade"` // 调色
}

// FilmSettings 随 GET /api/v1/cut/dialog 的 film 字段下发。
type FilmSettings struct {
	Comic FilmOptions `json:"comic"`
}

func DefaultFilm() FilmSettings {
	return FilmSettings{Comic: FilmOptions{true, true, true, true, true, true}}
}

func (o *FilmOptions) UnmarshalJSON(raw []byte) error {
	type plain FilmOptions
	next := plain(DefaultFilm().Comic)
	if err := json.Unmarshal(raw, &next); err != nil {
		return err
	}
	*o = FilmOptions(next)
	return nil
}

func (f *FilmSettings) UnmarshalJSON(raw []byte) error {
	type plain FilmSettings
	next := plain(DefaultFilm())
	if err := json.Unmarshal(raw, &next); err != nil {
		return err
	}
	*f = FilmSettings(next)
	return nil
}

// OrDefault 让没有设置过的服务器按全开处理。
func (f *FilmSettings) OrDefault() FilmSettings {
	if f == nil {
		return DefaultFilm()
	}
	return *f
}

// FilmUpdate 是后台提交的设置。和读取不同，提交时六项都要写明，
// 免得少传一项就把站长关掉的开关悄悄打开。
type FilmUpdate struct {
	Comic struct {
		Enabled   *bool `json:"enabled"`
		Dedupe    *bool `json:"dedupe"`
		Bilingual *bool `json:"bilingual"`
		Music     *bool `json:"music"`
		Sfx       *bool `json:"sfx"`
		Grade     *bool `json:"grade"`
	} `json:"comic"`
}

func (u FilmUpdate) Settings() (FilmSettings, error) {
	c := u.Comic
	for _, v := range []*bool{c.Enabled, c.Dedupe, c.Bilingual, c.Music, c.Sfx, c.Grade} {
		if v == nil {
			return FilmSettings{}, errors.New("请提交一键成片的全部六个开关")
		}
	}
	return FilmSettings{Comic: FilmOptions{*c.Enabled, *c.Dedupe, *c.Bilingual, *c.Music, *c.Sfx, *c.Grade}}, nil
}
