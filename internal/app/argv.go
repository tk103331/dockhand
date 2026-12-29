package app

import "errors"

// splitCommand splits a command line into argv without invoking a shell. It
// honors single quotes, double quotes and backslash escapes, so arguments with
// spaces or quotes survive:
//
//	splitCommand(`echo "hello world" 'a b' /path/with\ space`)
//	// => (["echo", "hello world", "a b", "/path/with space"], nil)
//
// It deliberately does no variable, glob, tilde or command expansion. An
// argument is tracked independently of its length, so an empty quoted argument
// ("") survives. Inside double quotes only \" and \\ are escapes; any other
// backslash is preserved literally. Incomplete quoting and dangling backslash
// escapes are validation errors the caller renders to the user.
func splitCommand(s string) ([]string, error) {
	var args []string
	var cur []rune
	started := false
	var inSingle, inDouble bool

	runes := []rune(s)
	for i := 0; i < len(runes); {
		r := runes[i]
		switch {
		case inSingle:
			if r == '\'' {
				inSingle = false
			} else {
				cur = append(cur, r)
			}
			i++
		case inDouble:
			switch r {
			case '"':
				inDouble = false
				i++
			case '\\':
				// Only \" and \\ are special inside double quotes; every other
				// backslash is ordinary and preserved.
				if i+1 < len(runes) && (runes[i+1] == '"' || runes[i+1] == '\\') {
					cur = append(cur, runes[i+1])
					i += 2
				} else {
					cur = append(cur, r)
					i++
				}
			default:
				cur = append(cur, r)
				i++
			}
		default:
			switch {
			case r == '\'':
				inSingle = true
				started = true
				i++
			case r == '"':
				inDouble = true
				started = true
				i++
			case r == '\\':
				if i+1 >= len(runes) {
					return nil, errors.New("command has a dangling backslash escape")
				}
				cur = append(cur, runes[i+1])
				started = true
				i += 2
			case r == ' ' || r == '\t' || r == '\n':
				if started {
					args = append(args, string(cur))
					cur = cur[:0]
					started = false
				}
				i++
			default:
				cur = append(cur, r)
				started = true
				i++
			}
		}
	}
	if inSingle || inDouble {
		return nil, errors.New("command has an unterminated quote")
	}
	if started {
		args = append(args, string(cur))
	}
	return args, nil
}
