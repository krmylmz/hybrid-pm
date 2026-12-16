// Package importlog is the structured log of a file import (FR-1004,
// FR-1005): each note has a stable code and arguments, so the web can show it
// in the user's language and group notes of the same kind, plus an English
// message for API clients.
package importlog

import (
	"fmt"
	"strings"
)

// Levels of a note.
const (
	Info    = "info"
	Warning = "warning"
)

// Note is one line of an import log.
type Note struct {
	Level   string            `json:"level"`
	Code    string            `json:"code"`
	Item    string            `json:"item,omitempty"` // the task / issue it is about, if any
	Args    map[string]string `json:"args,omitempty"`
	Message string            `json:"message"` // English
}

// Warn makes a warning. args are key, value pairs; the message may refer to
// them as {key}.
func Warn(code, item, msg string, args ...any) Note { return mk(Warning, code, item, msg, args) }

// Inform makes an informational note.
func Inform(code, item, msg string, args ...any) Note { return mk(Info, code, item, msg, args) }

func mk(level, code, item, msg string, args []any) Note {
	n := Note{Level: level, Code: code, Item: item}
	if len(args) > 0 {
		n.Args = make(map[string]string, len(args)/2)
	}
	for i := 0; i+1 < len(args); i += 2 {
		k, v := fmt.Sprint(args[i]), fmt.Sprint(args[i+1])
		n.Args[k] = v
		msg = strings.ReplaceAll(msg, "{"+k+"}", v)
	}
	if item != "" {
		msg = item + ": " + msg
	}
	n.Message = msg
	return n
}
