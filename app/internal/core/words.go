package core

import (
	"embed"
	"encoding/json"
	"path"
	"strings"
)

//go:embed words/*.json
var wordFiles embed.FS

// builtInWords is what the public pages, the emails about consent and WhatsApp say, in the languages that come with Vowtro.
// Every language needs the keys that English has.
var builtInWords = func() map[string]map[string]string {
	files, err := wordFiles.ReadDir("words")
	if err != nil {
		panic(err)
	}
	out := map[string]map[string]string{}
	for _, f := range files {
		b, err := wordFiles.ReadFile("words/" + f.Name())
		if err != nil {
			panic(err)
		}
		words := map[string]string{}
		if err := json.Unmarshal(b, &words); err != nil {
			panic(f.Name() + ": " + err.Error())
		}
		out[strings.TrimSuffix(f.Name(), path.Ext(f.Name()))] = words
	}
	return out
}()

// UseText is one use of personal data, as people read it.
type UseText struct {
	Key         string `json:"key"`
	Name        string `json:"name"`
	Description string `json:"description"`
}

// speech is everything Vowtro says to people in one language.
type speech struct {
	Language string
	Words    map[string]string
	Uses     []UseText
}

// only keeps the words that one page needs.
func (s speech) only(part string) map[string]string {
	words := map[string]string{}
	for k, v := range s.Words {
		if p := partOf(k); p == part || p == "" {
			words[k] = v
		}
	}
	return words
}

// say fills in the uses that a sentence names.
func (s speech) say(key string, uses ...string) string {
	return strings.ReplaceAll(s.Words[key], "{uses}", strings.Join(uses, ", "))
}

func (s speech) use(key string) (UseText, bool) {
	for _, u := range s.Uses {
		if u.Key == key {
			return u, true
		}
	}
	return UseText{}, false
}

func (s speech) names(keys []string) []string {
	var out []string
	for _, k := range keys {
		if u, ok := s.use(k); ok {
			out = append(out, u.Name)
		}
	}
	return out
}
