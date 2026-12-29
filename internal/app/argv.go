package app

// splitCommand splits a command line into argv without invoking a shell. It
// honors single quotes, double quotes and backslash escapes, so arguments with
// spaces or quotes survive:
//
//	splitCommand(`echo "hello world" 'a b' /path/with\ space`)
//	// => ["echo", "hello world", "a b", "/path/with space"]
//
// It deliberately does no variable, glob, tilde or command expansion.
func splitCommand(s string) []string {
	var args []string
	var cur []rune
	var inSingle, inDouble, escaped bool
	for _, r := range s {
		if escaped {
			cur = append(cur, r)
			escaped = false
			continue
		}
		if r == '\\' && !inSingle {
			escaped = true
			continue
		}
		switch {
		case r == '\'' && !inDouble:
			inSingle = !inSingle
		case r == '"' && !inSingle:
			inDouble = !inDouble
		case (r == ' ' || r == '\t' || r == '\n') && !inSingle && !inDouble:
			if len(cur) > 0 {
				args = append(args, string(cur))
				cur = cur[:0]
			}
		default:
			cur = append(cur, r)
		}
	}
	if len(cur) > 0 {
		args = append(args, string(cur))
	}
	return args
}
