package day1

func ErrorRate(errors, total int) (float64, bool) {
	if total == 0 {
		return 0, false
	}
	return float64(errors) * 100 / float64(total), true
}
