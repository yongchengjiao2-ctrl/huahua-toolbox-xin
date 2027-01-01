package cutjob

import (
	"encoding/json"
	"testing"
)

func TestFilmDefaults(t *testing.T) {
	all := DefaultFilm()
	off := all
	off.Comic.Music = false
	for raw, want := range map[string]FilmSettings{
		`{}`: all, `{"film":null}`: all, `{"film":{}}`: all, `{"film":{"comic":{}}}`: all,
		`{"film":{"comic":{"music":false}}}`:            off,
		`{"film":{"comic":{"music":false,"new":true}}}`: off,
	} {
		var v struct {
			Film *FilmSettings `json:"film"`
		}
		if err := json.Unmarshal([]byte(raw), &v); err != nil || v.Film.OrDefault() != want {
			t.Errorf("%s → %+v %v", raw, v.Film.OrDefault(), err)
		}
	}
}
