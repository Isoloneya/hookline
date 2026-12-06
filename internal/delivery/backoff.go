package delivery

import "time"

var schedule = []time.Duration{
	10 * time.Second,
	30 * time.Second,
	2 * time.Minute,
	10 * time.Minute,
	30 * time.Minute,
	time.Hour,
	3 * time.Hour,
}

func Backoff(attemptsDone int, random float64) time.Duration {
	index := attemptsDone - 1
	if index < 0 {
		index = 0
	}
	if index >= len(schedule) {
		index = len(schedule) - 1
	}
	factor := 0.8 + 0.4*random
	return time.Duration(float64(schedule[index]) * factor)
}
