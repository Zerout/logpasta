package main

import "testing"

func TestParseBaseURL(t *testing.T) {
	for _, tt := range []struct {
		value string
		want  string
	}{
		{value: "", want: ""},
		{value: " ", want: ""},
		{value: "https://paste.example.com", want: "https://paste.example.com"},
		{value: "https://paste.example.com/", want: "https://paste.example.com"},
		{value: " https://paste.example.com\n", want: "https://paste.example.com"},
		{value: "HTTPS://paste.example.com", want: "https://paste.example.com"},
		{value: "https://paste.example.com:8443", want: "https://paste.example.com:8443"},
		{value: "http://192.0.2.1:3001", want: "http://192.0.2.1:3001"},
		{value: "http://[2001:db8::1]:3001/", want: "http://[2001:db8::1]:3001"},
	} {
		t.Run(tt.value, func(t *testing.T) {
			got, err := parseBaseURL(tt.value)
			if err != nil {
				t.Fatal(err)
			}
			if got != tt.want {
				t.Errorf("got=%q, want=%q", got, tt.want)
			}
		})
	}
}

func TestParseBaseURLRejectsInvalidValues(t *testing.T) {
	for _, value := range []string{
		"paste.example.com",
		"//paste.example.com",
		"ftp://paste.example.com",
		"https://",
		"https:///",
		"https://:8443",
		"https:paste.example.com",
		"https://paste.example.com/logs",
		"https://paste.example.com//",
		"https://paste.example.com?a=b",
		"https://paste.example.com?",
		"https://paste.example.com#a",
		"https://user@paste.example.com",
		"https://user:password@paste.example.com",
		"https://paste.example.com:port",
		"https://paste.example .com",
		"https://paste.example.com\nhttps://other.example",
		`"https://paste.example.com"`,
	} {
		t.Run(value, func(t *testing.T) {
			if got, err := parseBaseURL(value); err == nil {
				t.Errorf("got=%q, want an error", got)
			}
		})
	}
}
