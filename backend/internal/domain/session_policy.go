package domain

const DefaultSessionIdleTimeoutMinutes = 30

func ValidSessionIdleTimeoutMinutes(minutes int) bool {
	return minutes >= 5 && minutes <= 1440
}

const MaxTrustedSessionIdleMinutes = 7 * 24 * 60

func ValidTrustedSessionIdleMinutes(minutes int) bool {
	return minutes >= 5 && minutes <= MaxTrustedSessionIdleMinutes
}
