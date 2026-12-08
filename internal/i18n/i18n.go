package i18n

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync/atomic"
)

const BaseLang = "en"

// nameKey holds the language name for the picker, read from the file itself, not from en.json
const nameKey = "lang.name"

var langPattern = regexp.MustCompile(`^[A-Za-z]{2,3}([-_][A-Za-z0-9]+)*$`)

type Locale struct {
	Code string
	Name string
	msgs map[string]string
}

type catalog struct {
	byCode map[string]*Locale
	list   []*Locale
	def    *Locale
}

var current atomic.Pointer[catalog]

// Load reads every <lang>.json in dir, each one on top of en.json. en.json and the
// default language must exist, a broken file of any language stops the start.
func Load(dir, defLang string) error {
	if !langPattern.MatchString(defLang) {
		return fmt.Errorf("i18n: BOT_LANG %q: expected a language code like en or ru", defLang)
	}

	base, err := readFile(dir, BaseLang)
	if err != nil {
		return err
	}

	entries, err := os.ReadDir(dir)
	if err != nil {
		return fmt.Errorf("i18n: read dir %s: %w", dir, err)
	}

	c := &catalog{byCode: make(map[string]*Locale)}
	for _, e := range entries {
		code, ok := strings.CutSuffix(e.Name(), ".json")
		if e.IsDir() || !ok || !langPattern.MatchString(code) {
			continue
		}
		raw := base
		if code != BaseLang {
			if raw, err = readFile(dir, code); err != nil {
				return err
			}
		}
		l := &Locale{Code: code, Name: raw[nameKey], msgs: merge(base, raw)}
		if strings.TrimSpace(l.Name) == "" {
			l.Name = code
		}
		c.byCode[code] = l
		c.list = append(c.list, l)
	}
	sort.Slice(c.list, func(i, j int) bool { return c.list[i].Code < c.list[j].Code })

	def, ok := c.byCode[defLang]
	if !ok {
		path := filepath.Join(dir, defLang+".json")
		return fmt.Errorf("i18n: locale file %s not found (LOCALES_DIR=%q, BOT_LANG=%q)", path, dir, defLang)
	}
	c.def = def

	current.Store(c)
	return nil
}

func merge(base, overlay map[string]string) map[string]string {
	merged := make(map[string]string, len(base))
	for k, v := range base {
		merged[k] = v
	}
	for k, v := range overlay {
		if strings.TrimSpace(v) != "" {
			merged[k] = v
		}
	}
	return merged
}

func readFile(dir, lang string) (map[string]string, error) {
	path := filepath.Join(dir, lang+".json")

	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, fmt.Errorf("i18n: locale file %s not found (LOCALES_DIR=%q, BOT_LANG=%q)", path, dir, lang)
		}
		return nil, fmt.Errorf("i18n: read %s: %w", path, err)
	}

	result := make(map[string]string)
	if err := json.Unmarshal(data, &result); err != nil {
		return nil, fmt.Errorf("i18n: parse %s: %w", path, err)
	}
	return result, nil
}

// Default is the BOT_LANG locale
func Default() *Locale {
	c := current.Load()
	if c == nil {
		return nil
	}
	return c.def
}

// Get falls back to the default locale for an empty or unknown code, a file may be gone since the user picked it
func Get(code string) *Locale {
	c := current.Load()
	if c == nil {
		return nil
	}
	if l, ok := c.byCode[code]; ok {
		return l
	}
	return c.def
}

func Has(code string) bool {
	c := current.Load()
	if c == nil {
		return false
	}
	_, ok := c.byCode[code]
	return ok
}

func Available() []*Locale {
	c := current.Load()
	if c == nil {
		return nil
	}
	return c.list
}

func (l *Locale) T(key string, args ...any) string {
	text := l.lookup(key)
	if len(args) == 0 {
		return text
	}
	return fmt.Sprintf(text, args...)
}

func (l *Locale) Plural(key string, n int) string {
	forms := strings.Split(l.lookup(key), "|")

	switch len(forms) {
	case 1:
		return forms[0]
	case 2:
		if n == 1 {
			return forms[0]
		}
		return forms[1]
	default:
		return forms[slavicForm(n)]
	}
}

func slavicForm(n int) int {
	if n < 0 {
		n = -n
	}
	switch {
	case n%10 == 1 && n%100 != 11:
		return 0
	case n%10 >= 2 && n%10 <= 4 && (n%100 < 10 || n%100 >= 20):
		return 1
	default:
		return 2
	}
}

// nil-safe: falls back to the default locale, then to the key itself
func (l *Locale) lookup(key string) string {
	if l == nil {
		l = Default()
		if l == nil {
			return key
		}
	}
	if text, ok := l.msgs[key]; ok {
		return text
	}
	return key
}
