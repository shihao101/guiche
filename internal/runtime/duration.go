package runtime

import "time"

// runtimeDurationFromSeconds converts operator-configured seconds without
// introducing an arbitrary ceiling or allowing time.Duration overflow.
func runtimeDurationFromSeconds(seconds int64) time.Duration {
	if seconds <= 0 {
		return 0
	}
	maxSeconds := int64((1<<63 - 1) / int64(time.Second))
	if seconds > maxSeconds {
		return time.Duration(1<<63 - 1)
	}
	return time.Duration(seconds) * time.Second
}

// leaseHeartbeatInterval derives a heartbeat interval from the configured
// lease duration. The interval remains positive even for a one-second lease.
func leaseHeartbeatInterval(leaseSeconds int) time.Duration {
	if leaseSeconds <= 0 {
		return 0
	}
	return runtimeDurationFromSeconds(int64(leaseSeconds)) / 3
}

func WorkerLeaseHeartbeatInterval(leaseSeconds int) time.Duration {
	return leaseHeartbeatInterval(leaseSeconds)
}
