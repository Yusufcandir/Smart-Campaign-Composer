package provider

import (
	"fmt"
	"math/rand/v2"
	"net/http"
	"strconv"
	"time"
)

// Rates her davranışın 0-1 arası olasılığıdır; kalan istekler normal yanıt alır.
type Rates struct {
	Error, Throttle, Drop, Slow float64
}

// RatesFromEnv oranları ortam değişkenlerinden okur. Eksik veya geçersiz değer hatadır.
func RatesFromEnv(getenv func(string) string) (Rates, error) {
	var rates Rates
	total := 0.0
	for _, v := range []struct {
		name string
		rate *float64
	}{
		{"PROVIDER_ERROR_RATE", &rates.Error},
		{"PROVIDER_THROTTLE_RATE", &rates.Throttle},
		{"PROVIDER_DROP_RATE", &rates.Drop},
		{"PROVIDER_SLOW_RATE", &rates.Slow},
	} {
		value, err := strconv.ParseFloat(getenv(v.name), 64)
		if err != nil || !(value >= 0 && value <= 1) {
			return Rates{}, fmt.Errorf("%s 0 ile 1 arasında olmalı: %q", v.name, getenv(v.name))
		}
		*v.rate = value
		total += value
	}
	if total > 1 {
		return Rates{}, fmt.Errorf("provider oranlarının toplamı 1'i aşıyor: %g", total)
	}
	return rates, nil
}

// Random davranışı oranlara göre seçer.
func Random(rates Rates) func() Behavior {
	return func() Behavior {
		b := Behavior{Delay: 50*time.Millisecond + rand.N(100*time.Millisecond)}
		p := rand.Float64()
		switch {
		case p < rates.Error:
			b.Status = http.StatusInternalServerError
		case p < rates.Error+rates.Throttle:
			b.Status = http.StatusTooManyRequests
			b.RetryAfter = retryAfter(time.Duration(1+rand.IntN(2)) * time.Second)
		case p < rates.Error+rates.Throttle+rates.Drop:
			b.Drop = true
		case p < rates.Error+rates.Throttle+rates.Drop+rates.Slow:
			b.Delay = 7 * time.Second // istemcinin 5 saniyelik süresini aşar
		}
		return b
	}
}
