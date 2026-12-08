package i18n

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"
)

var verbPattern = regexp.MustCompile(`%(\[\d+\])?[-+# 0-9.]*[a-zA-Z%]`)

func writeLocale(t *testing.T, dir, lang string, values map[string]string) {
	t.Helper()
	data, err := json.Marshal(values)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, lang+".json"), data, 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestLoadFallsBackToBase(t *testing.T) {
	dir := t.TempDir()
	writeLocale(t, dir, "en", map[string]string{"a": "A", "b": "B", "c": "C"})
	writeLocale(t, dir, "de", map[string]string{"a": "Aa", "c": ""})

	if err := Load(dir, "de"); err != nil {
		t.Fatal(err)
	}

	cases := map[string]string{"a": "Aa", "b": "B", "c": "C", "missing": "missing"}
	for key, want := range cases {
		if got := Default().T(key); got != want {
			t.Errorf("T(%q) = %q, want %q", key, got, want)
		}
	}
}

func TestLoadErrors(t *testing.T) {
	dir := t.TempDir()

	if err := Load(dir, "en"); err == nil {
		t.Error("want an error: no en.json")
	}

	writeLocale(t, dir, "en", map[string]string{"a": "A"})
	if err := Load(dir, "fr"); err == nil {
		t.Error("want an error: no fr.json")
	}
	if err := Load(dir, "../en"); err == nil {
		t.Error("want an error: bad language code")
	}
}

func TestT(t *testing.T) {
	dir := t.TempDir()
	writeLocale(t, dir, "en", map[string]string{"hi": "Hi, %[2]s and %[1]s", "plain": "100%"})
	if err := Load(dir, "en"); err != nil {
		t.Fatal(err)
	}

	if got := Default().T("hi", "Ann", "Bob"); got != "Hi, Bob and Ann" {
		t.Errorf("got %q", got)
	}
	if got := Default().T("plain"); got != "100%" {
		t.Errorf("no args must skip formatting, got %q", got)
	}
}

func TestPlural(t *testing.T) {
	dir := t.TempDir()
	writeLocale(t, dir, "en", map[string]string{"two": "file|files", "three": "файл|файла|файлов", "one": "x"})
	if err := Load(dir, "en"); err != nil {
		t.Fatal(err)
	}

	cases := []struct {
		key  string
		n    int
		want string
	}{
		{"two", 1, "file"}, {"two", 0, "files"}, {"two", 2, "files"}, {"two", 21, "files"},
		{"three", 1, "файл"}, {"three", 2, "файла"}, {"three", 5, "файлов"},
		{"three", 11, "файлов"}, {"three", 12, "файлов"}, {"three", 21, "файл"},
		{"three", 22, "файла"}, {"three", 111, "файлов"}, {"three", 0, "файлов"},
		{"one", 5, "x"},
	}
	for _, c := range cases {
		if got := Default().Plural(c.key, c.n); got != c.want {
			t.Errorf("Default().Plural(%q, %d) = %q, want %q", c.key, c.n, got, c.want)
		}
	}
}

func TestLoadAllLocales(t *testing.T) {
	dir := t.TempDir()
	writeLocale(t, dir, "en", map[string]string{"lang.name": "English", "a": "A", "b": "B"})
	writeLocale(t, dir, "ru", map[string]string{"lang.name": "Русский", "a": "А"})
	writeLocale(t, dir, "de", map[string]string{"a": "Aa"})
	if err := os.WriteFile(filepath.Join(dir, "notes.txt"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}

	if err := Load(dir, "ru"); err != nil {
		t.Fatal(err)
	}

	var codes []string
	for _, l := range Available() {
		codes = append(codes, l.Code+"="+l.Name)
	}
	if got := strings.Join(codes, ","); got != "de=de,en=English,ru=Русский" {
		t.Errorf("available = %s", got)
	}
	if got := Get("de").T("b"); got != "B" {
		t.Errorf("de must fall back to en, got %q", got)
	}
	if got := Get("fr").Code; got != "ru" {
		t.Errorf("unknown code must give BOT_LANG, got %q", got)
	}
	if got := Get("").T("a"); got != "А" {
		t.Errorf("empty code must give BOT_LANG, got %q", got)
	}
	if !Has("de") || Has("fr") {
		t.Error("Has is wrong")
	}

	writeLocale(t, dir, "es", nil)
	if err := os.WriteFile(filepath.Join(dir, "es.json"), []byte("{broken"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := Load(dir, "ru"); err == nil {
		t.Error("a broken locale file must stop the start")
	}
}

func TestShippedLocales(t *testing.T) {
	load := func(lang string) map[string]string {
		m, err := readFile("../../locales", lang)
		if err != nil {
			t.Fatal(err)
		}
		return m
	}
	en, ru := load("en"), load("ru")

	for key, enText := range en {
		ruText, ok := ru[key]
		if !ok {
			t.Errorf("ru.json lacks key %q", key)
			continue
		}
		if enText == "" || ruText == "" {
			t.Errorf("empty translation %q", key)
		}
		if a, b := verbs(enText), verbs(ruText); !equal(a, b) {
			t.Errorf("%q: placeholders en %v and ru %v differ", key, a, b)
		}
	}
	for key := range ru {
		if _, ok := en[key]; !ok {
			t.Errorf("en.json lacks key %q", key)
		}
	}
}

func verbs(text string) []string {
	found := verbPattern.FindAllString(text, -1)
	sort.Strings(found)
	return found
}

func equal(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}
