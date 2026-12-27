package time

import "syscall"

var evalShift = readEvalShift()

func readEvalShift() int64 {
	value, found := syscall.Getenv("EVAL_CLOCK_SHIFT")
	if !found {
		return 0
	}
	sign, total := int64(1), int64(0)
	for i, c := range []byte(value) {
		switch {
		case i == 0 && c == '-':
			sign = -1
		case c >= '0' && c <= '9':
			total = total*10 + int64(c-'0')
		default:
			return 0
		}
	}
	return sign * total
}

func EvalRealNow() Time {
	return Now().Add(-Duration(evalShift) * Second)
}
