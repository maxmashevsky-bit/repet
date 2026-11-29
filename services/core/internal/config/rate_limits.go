package config

import (
	"fmt"
	"os"
	"strconv"
)

type RatePolicy string

const (
	RateLoginFailures RatePolicy = "RATE_LIMIT_LOGIN_FAILURES_PER_5_MINUTES"
	RateRegisterIP    RatePolicy = "RATE_LIMIT_REGISTER_IP_PER_HOUR"
	RateRegisterTotal RatePolicy = "RATE_LIMIT_REGISTER_TOTAL_PER_HOUR"
	RateResetEmail    RatePolicy = "RATE_LIMIT_RESET_EMAIL_PER_HOUR"
	RateResetIP       RatePolicy = "RATE_LIMIT_RESET_IP_PER_15_MINUTES"
	RateVerifyMinute  RatePolicy = "RATE_LIMIT_VERIFY_PER_MINUTE"
	RateVerifyHour    RatePolicy = "RATE_LIMIT_VERIFY_PER_HOUR"
	RateMessages      RatePolicy = "RATE_LIMIT_MESSAGES_PER_MINUTE"
	RateFiles         RatePolicy = "RATE_LIMIT_FILES_PER_MINUTE"
	RatePDF           RatePolicy = "RATE_LIMIT_PDF_PER_MINUTE"
	RateAPI           RatePolicy = "RATE_LIMIT_API_PER_MINUTE"
)

var defaultRateLimits = map[RatePolicy]int{
	RateLoginFailures: 5,
	RateRegisterIP:    5,
	RateRegisterTotal: 60,
	RateResetEmail:    3,
	RateResetIP:       10,
	RateVerifyMinute:  1,
	RateVerifyHour:    5,
	RateMessages:      60,
	RateFiles:         10,
	RatePDF:           5,
	RateAPI:           300,
}

func loadRateLimits() (map[RatePolicy]int, error) {
	overrides := make(map[RatePolicy]int)
	for policy := range defaultRateLimits {
		raw, ok := os.LookupEnv(string(policy))
		if !ok {
			continue
		}
		value, err := strconv.Atoi(raw)
		if err != nil || value < 1 || value > 10000 {
			return nil, fmt.Errorf("%s must be an integer between 1 and 10000", policy)
		}
		overrides[policy] = value
	}
	return overrides, nil
}

func (c Config) RateLimit(policy RatePolicy) int {
	if value := c.rateLimits[policy]; value > 0 {
		return value
	}
	return defaultRateLimits[policy]
}
