package main

import (
	"bytes"
	"context"
	"errors"
	"flag"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"
)

// TestMain lets tests run the whole program: started with this variable, the
// test binary behaves like LogPasta.
func TestMain(m *testing.M) {
	if os.Getenv("TEST_RUN_LOGPASTA") != "" {
		main()
		return
	}
	os.Exit(m.Run())
}

// logPastaCommand returns a command that runs LogPasta in an empty folder, and
// stops it at the end of the test at the latest.
func logPastaCommand(t *testing.T, environment []string, args ...string) *exec.Cmd {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	t.Cleanup(cancel)
	cmd := exec.CommandContext(ctx, os.Args[0], args...)
	cmd.Dir = t.TempDir()
	cmd.Env = append(os.Environ(), "TEST_RUN_LOGPASTA=1")
	cmd.Env = append(cmd.Env, environment...)
	return cmd
}

func TestSetFlagsFromEnvironment(t *testing.T) {
	type settings struct {
		title    string
		showDocs bool
		limit    int
		maxSize  int64
	}
	defaults := settings{title: "LogPasta", showDocs: true, limit: 0, maxSize: 2}

	for _, tt := range []struct {
		description string
		environment map[string]string
		args        []string
		want        settings
		errorWant   string
	}{
		{
			description: "nothing set",
			want:        defaults,
		},
		{
			description: "environment variables",
			environment: map[string]string{
				"LP_TITLE": "My logs", "LP_SHOW_DOCS": "false", "LP_PER_MINUTE_LIMIT": "10", "LP_MAX_SIZE": "20",
			},
			want: settings{title: "My logs", showDocs: false, limit: 10, maxSize: 20},
		},
		{
			description: "flags take precedence",
			environment: map[string]string{"LP_TITLE": "From environment", "LP_PER_MINUTE_LIMIT": "10"},
			args:        []string{"-title", "From flag"},
			want:        settings{title: "From flag", showDocs: true, limit: 10, maxSize: 2},
		},
		{
			description: "flags can set the default again",
			environment: map[string]string{"LP_PER_MINUTE_LIMIT": "10", "LP_SHOW_DOCS": "no"},
			args:        []string{"-perminutelimit", "0", "-showdocs"},
			want:        defaults,
		},
		{
			description: "empty variables, as Docker Compose passes them",
			environment: map[string]string{"LP_TITLE": "", "LP_SHOW_DOCS": "", "LP_PER_MINUTE_LIMIT": "", "LP_MAX_SIZE": ""},
			want:        defaults,
		},
		{
			description: "number that isn't one",
			environment: map[string]string{"LP_PER_MINUTE_LIMIT": "ten"},
			errorWant:   `LP_PER_MINUTE_LIMIT has the invalid value "ten"`,
		},
		{
			description: "neither yes nor no",
			environment: map[string]string{"LP_SHOW_DOCS": "maybe"},
			errorWant:   `LP_SHOW_DOCS has the invalid value "maybe"`,
		},
	} {
		t.Run(tt.description, func(t *testing.T) {
			flags := flag.NewFlagSet("logpasta", flag.ContinueOnError)
			flags.SetOutput(io.Discard)
			var got settings
			flags.StringVar(&got.title, "title", defaults.title, "")
			flags.BoolVar(&got.showDocs, "showdocs", defaults.showDocs, "")
			flags.IntVar(&got.limit, "perminutelimit", defaults.limit, "")
			flags.Int64Var(&got.maxSize, "maxsize", defaults.maxSize, "")

			err := setFlagsFromEnvironment(flags, func(name string) string { return tt.environment[name] })
			if tt.errorWant != "" {
				if err == nil || !strings.Contains(err.Error(), tt.errorWant) {
					t.Fatalf("err=%v, want it to contain %q", err, tt.errorWant)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if err := flags.Parse(tt.args); err != nil {
				t.Fatal(err)
			}
			if got != tt.want {
				t.Errorf("got  %+v\nwant %+v", got, tt.want)
			}
		})
	}
}

func TestYesAndNoInTheEnvironment(t *testing.T) {
	for value, want := range map[string]bool{
		"true": true, "TRUE": true, "1": true, "y": true, "yes": true, "On": true,
		"false": false, "False": false, "0": false, "n": false, "No": false, "off": false,
	} {
		t.Run(value, func(t *testing.T) {
			flags := flag.NewFlagSet("logpasta", flag.ContinueOnError)
			got := flags.Bool("showdocs", !want, "")
			if err := setFlagsFromEnvironment(flags, func(string) string { return value }); err != nil {
				t.Fatal(err)
			}
			if *got != want {
				t.Errorf("LP_SHOW_DOCS=%s means %v, want %v", value, *got, want)
			}
		})
	}
}

func TestUnknownVariables(t *testing.T) {
	got := unknownVariables([]string{
		"PATH=/bin", "PORT=3001", "HELP_ME=1", "LP_BEHIND_PROXY=y", "LP_CLIENT_IP_HEADER=X-Real-IP",
		"LP_TITLE=x", "LP_PER_MINUTE_LIMIT=5", "LP_PERMINUTELIMIT=5", "LP_COLOR=red",
	})
	want := []string{
		"ignoring the unknown environment variable LP_COLOR",
		"ignoring the unknown environment variable LP_PERMINUTELIMIT. Did you mean LP_PER_MINUTE_LIMIT?",
	}
	if !slices.Equal(got, want) {
		t.Errorf("got  %q\nwant %q", got, want)
	}
}

func TestInvalidVariableStopsTheProgram(t *testing.T) {
	output, err := logPastaCommand(t, []string{"PORT=0", "LP_MAX_SIZE=huge"}).CombinedOutput()
	if exit, ok := errors.AsType[*exec.ExitError](err); !ok || exit.ExitCode() != 1 {
		t.Errorf("err=%v, want exit code 1", err)
	}
	if want := `LP_MAX_SIZE has the invalid value "huge"`; !strings.Contains(string(output), want) {
		t.Errorf("output %q does not contain %q", output, want)
	}
}

func TestSettingsReachTheServer(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	address := listener.Addr().String()
	listener.Close() // LogPasta needs the port now.
	_, port, err := net.SplitHostPort(address)
	if err != nil {
		t.Fatal(err)
	}

	cmd := logPastaCommand(t,
		[]string{"PORT=" + port, "LP_TITLE=Title from variable", "LP_SUBTITLE=Subtitle from variable"},
		"-title", "Title from flag")
	var output bytes.Buffer
	cmd.Stdout, cmd.Stderr = &output, &output
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := cmd.Process.Kill(); err != nil {
			t.Error(err)
		}
		cmd.Wait()
		if t.Failed() {
			t.Log(output.String())
		}
	}()

	var homepage string
	for range 100 {
		if resp, err := http.Get("http://" + address); err == nil {
			body, err := io.ReadAll(resp.Body)
			resp.Body.Close()
			if err != nil {
				t.Fatal(err)
			}
			homepage = string(body)
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	for _, want := range []string{"Title from flag", "Subtitle from variable"} {
		if !strings.Contains(homepage, want) {
			t.Errorf("homepage does not contain %q", want)
		}
	}
	if unwanted := "Title from variable"; strings.Contains(homepage, unwanted) {
		t.Errorf("homepage contains %q, but the flag takes precedence", unwanted)
	}
}

func TestAllSettingsAreDocumented(t *testing.T) {
	output, err := logPastaCommand(t, []string{"LP_COLOR=red"}, "-h").CombinedOutput()
	help := string(output)
	if err != nil {
		t.Fatalf("%v: %s", err, help)
	}
	if want := "WARNING: ignoring the unknown environment variable LP_COLOR"; !strings.Contains(help, want) {
		t.Errorf("output does not contain %q", want)
	}
	readme, err := os.ReadFile("../../README.md")
	if err != nil {
		t.Fatal(err)
	}

	variables := slices.Clone(otherVariables)
	for _, variable := range flagVariables {
		variables = append(variables, variable)
	}
	example, err := os.ReadFile("../../.env.example")
	if err != nil {
		t.Fatal(err)
	}
	for _, variable := range variables {
		if !regexp.MustCompile("(?m)^\\| `" + variable + "` +\\| [^`]").Match(readme) {
			t.Errorf("the README does not explain %s", variable)
		}
		if !regexp.MustCompile("(?m)^" + variable + "=$").Match(example) {
			t.Errorf(".env.example does not contain %s", variable)
		}
	}

	names := 0
	for _, match := range regexp.MustCompile(`(?m)^  -([a-z]+)(?: .*)?\n\s+(.*)$`).FindAllStringSubmatch(help, -1) {
		name, usage := match[1], match[2]
		names++
		variable, ok := flagVariables[name]
		if !ok {
			t.Errorf("-%s has no environment variable", name)
			continue
		}
		if !strings.Contains(usage, "environment variable: "+variable) {
			t.Errorf("the help for -%s does not mention %s: %q", name, variable, usage)
		}
		row := regexp.MustCompile("(?m)^\\| `-" + name + "` +\\| `" + variable + "` +\\|")
		if !row.Match(readme) {
			t.Errorf("the README does not list -%s together with %s", name, variable)
		}
	}
	if got, want := names, len(flagVariables); got != want {
		t.Errorf("found %d flags in the help, want %d", got, want)
	}
}
