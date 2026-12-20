package main

import (
	"testing"
	"time"
)

func TestNewHTTPServerLimitsSlowClients(t *testing.T) {
	for _, tt := range []struct {
		description         string
		maxPasteMiB         int64
		requestTimeoutWant  time.Duration
		readHeaderTimeoutUB time.Duration
	}{
		{
			description:         "default paste size gets the five-minute minimum",
			maxPasteMiB:         2,
			requestTimeoutWant:  5 * time.Minute,
			readHeaderTimeoutUB: 30 * time.Second,
		},
		{
			description:         "large paste sizes get a minute per MiB",
			maxPasteMiB:         100,
			requestTimeoutWant:  100 * time.Minute,
			readHeaderTimeoutUB: 30 * time.Second,
		},
		{
			description:         "nonsensical sizes still get the minimum",
			maxPasteMiB:         -1,
			requestTimeoutWant:  5 * time.Minute,
			readHeaderTimeoutUB: 30 * time.Second,
		},
	} {
		t.Run(tt.description, func(t *testing.T) {
			s := newHTTPServer(":0", tt.maxPasteMiB)

			if s.ReadHeaderTimeout <= 0 || s.ReadHeaderTimeout > tt.readHeaderTimeoutUB {
				t.Errorf("ReadHeaderTimeout=%v, want >0 and <=%v", s.ReadHeaderTimeout, tt.readHeaderTimeoutUB)
			}
			if got, want := s.ReadTimeout, tt.requestTimeoutWant; got != want {
				t.Errorf("ReadTimeout=%v, want=%v", got, want)
			}
			if got, want := s.WriteTimeout, tt.requestTimeoutWant; got != want {
				t.Errorf("WriteTimeout=%v, want=%v", got, want)
			}
			if s.IdleTimeout <= 0 {
				t.Errorf("IdleTimeout=%v, want >0", s.IdleTimeout)
			}
			if s.MaxHeaderBytes <= 0 || s.MaxHeaderBytes > 1<<20 {
				t.Errorf("MaxHeaderBytes=%d, want >0 and below the 1 MiB default", s.MaxHeaderBytes)
			}
			if got, want := s.Addr, ":0"; got != want {
				t.Errorf("Addr=%q, want=%q", got, want)
			}
		})
	}
}
