package pyvm

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
)

func (m *Machine) print(args []value, names []string) (string, error) {
	n := len(args) - len(names)
	sep, end := " ", "\n"
	for i, k := range names {
		v := args[n+i]
		if v.Kind != "str" {
			return "", errors.New("print options must be strings")
		}
		switch k {
		case "sep":
			sep = v.S
		case "end":
			end = v.S
		default:
			return "", fmt.Errorf("unknown print option %q", k)
		}
	}
	w := printer{walk: walk{left: m.limit, path: make(map[int]bool)}}
	for i, v := range args[:n] {
		if i > 0 {
			w.write(sep)
		}
		w.render(m, v, false)
		if w.err != nil {
			return "", w.err
		}
	}
	w.write(end)
	return w.buf.String(), w.err
}

type printer struct {
	walk
	buf strings.Builder
	err error
}

func (w *printer) write(s string) {
	if w.err == nil {
		w.err = w.spend(int64(len(s)))
		if w.err == nil {
			w.buf.WriteString(s)
		}
	}
}

func (w *printer) render(m *Machine, v value, repr bool) {
	if w.err != nil {
		return
	}
	if len(w.path) > maxDepth {
		w.err = ErrLimit
		return
	}
	if w.err = w.spend(slotCost); w.err != nil {
		return
	}
	switch v.Kind {
	case "":
		w.write("None")
	case "int":
		w.write(strconv.FormatInt(v.I, 10))
	case "float":
		s := strconv.FormatFloat(v.F, 'g', -1, 64)
		if !strings.ContainsAny(s, ".e") {
			s += ".0"
		}
		w.write(s)
	case "bool":
		if v.I != 0 {
			w.write("True")
		} else {
			w.write("False")
		}
	case "str":
		if !repr {
			w.write(v.S)
			return
		}
		w.write("'")
		for _, r := range v.S {
			if w.err != nil {
				return
			}
			if r == '\'' || r == '\\' || !strconv.IsPrint(r) {
				escaped := strconv.QuoteRune(r)
				w.write(escaped[1 : len(escaped)-1])
			} else {
				w.write(string(r))
			}
		}
		w.write("'")
	case "list", "tuple", "dict":
		open, close := "[", "]"
		if v.Kind == "dict" {
			open, close = "{", "}"
		} else if v.Kind == "tuple" {
			open, close = "(", ")"
		}
		w.write(open)
		if w.path[v.Ref] {
			w.write("..." + close)
			return
		}
		w.path[v.Ref] = true
		items := m.obj(v).Items
		for i, item := range items {
			if w.err != nil {
				return
			}
			if v.Kind == "dict" && i%2 == 1 {
				w.write(": ")
			} else if i > 0 {
				w.write(", ")
			}
			w.render(m, item, true)
		}
		if v.Kind == "tuple" && len(items) == 1 {
			w.write(",")
		}
		delete(w.path, v.Ref)
		w.write(close)
	default:
		w.write("<" + v.Kind + ">")
	}
}
