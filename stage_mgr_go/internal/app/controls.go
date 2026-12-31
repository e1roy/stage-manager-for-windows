package app

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"log"

	"github.com/egoist/mygo/i18n"
)

// controlWords are the words MyGo's own controls say, as the app has them.
var controlWords *i18n.Catalog

// sayControls has MyGo's controls speak the language of the settings: the
// field a shortcut is recorded in says what to do in MyGo's words, which
// know nothing of the app's (package internal/i18n) and would stay English.
// Only those words are replaced: MyGo's own choice of a language would
// change the fonts of every window too. Main thread, as the app starts and
// as the language changes.
func (a *App) sayControls() {
	tr := a.tr()
	words, err := json.Marshal(map[string]string{
		"mygo.pressShortcut": tr.PressShortcut,
		"mygo.clear":         tr.Remove,
		"mygo.cancel":        tr.Cancel,
	})
	if err != nil {
		log.Println("stagebar: the controls' words:", err)
		return
	}
	// MyGo reads a language from a file system, of a file named after it. The
	// app is English to MyGo, as it is not told of any other.
	var buf bytes.Buffer
	z := zip.NewWriter(&buf)
	if f, err := z.Create("en.json"); err == nil {
		f.Write(words)
	}
	z.Close()
	files, err := zip.NewReader(bytes.NewReader(buf.Bytes()), int64(buf.Len()))
	if err == nil && controlWords != nil {
		err = controlWords.Set(files)
	} else if err == nil {
		if controlWords, err = i18n.NewCatalog(files, "en"); err == nil {
			i18n.Register(controlWords)
		}
	}
	if err != nil {
		log.Println("stagebar: the controls' words:", err)
	}
}
