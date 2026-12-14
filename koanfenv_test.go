package koanfenv_test

import (
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/knadh/koanf/v2"
	"github.com/seeruk/koanfenv"
	"github.com/shoenig/test"
	"github.com/shoenig/test/must"
)

func TestReadIgnoresUnmappedVariables(t *testing.T) {
	t.Setenv("KOANFENV_MAPPED", "value")
	t.Setenv("KOANFENV_UNMAPPED", "ignored")

	got, err := koanfenv.Provider(".", koanfenv.Map{
		"KOANFENV_MAPPED": koanfenv.String("mapped"),
	}).Read()

	must.NoError(t, err)
	test.Eq(t, map[string]any{"mapped": "value"}, got)
}

func TestReadSkipsUnsetVariables(t *testing.T) {
	t.Setenv("KOANFENV_SET", "value")
	unsetenv(t, "KOANFENV_UNSET")

	got, err := koanfenv.Provider(".", koanfenv.Map{
		"KOANFENV_SET":   koanfenv.String("set"),
		"KOANFENV_UNSET": koanfenv.String("unset"),
	}).Read()

	must.NoError(t, err)
	test.Eq(t, map[string]any{"set": "value"}, got)
}

func TestReadDecodesSetButEmptyStringVariableAsEmptyString(t *testing.T) {
	t.Setenv("KOANFENV_EMPTY", "")

	got, err := koanfenv.Provider(".", koanfenv.Map{
		"KOANFENV_EMPTY": koanfenv.String("empty"),
	}).Read()

	must.NoError(t, err)
	test.Eq(t, map[string]any{"empty": ""}, got)
}

func TestLoadRejectsSetButEmptyIntVariableAndKeepsEarlierValue(t *testing.T) {
	t.Setenv("KOANFENV_PORT", "")

	config := koanf.New(".")
	must.NoError(t, config.Set("server.port", 8080))

	err := config.Load(koanfenv.Provider(".", koanfenv.Map{
		"KOANFENV_PORT": koanfenv.Int("server.port"),
	}), nil)

	must.ErrorContains(t, err, `"KOANFENV_PORT"`)
	test.EqOp(t, 8080, config.Int("server.port"))
}

func TestMappingsDecodeValuesToTheirTypes(t *testing.T) {
	tests := []struct {
		name    string
		value   string
		mapping koanfenv.Mapping
		want    any
	}{
		{
			name:    "String keeps the value as is",
			value:   "localhost",
			mapping: koanfenv.String("value"),
			want:    "localhost",
		},
		{
			name:    "Bool decodes a bool",
			value:   "true",
			mapping: koanfenv.Bool("value"),
			want:    true,
		},
		{
			name:    "Int decodes an int",
			value:   "8080",
			mapping: koanfenv.Int("value"),
			want:    8080,
		},
		{
			name:    "Float64 decodes a float64",
			value:   "1.5",
			mapping: koanfenv.Float64("value"),
			want:    1.5,
		},
		{
			name:    "Duration decodes a time.Duration",
			value:   "5s",
			mapping: koanfenv.Duration("value"),
			want:    5 * time.Second,
		},
		{
			name:  "Parse decodes with the given function",
			value: "production",
			mapping: koanfenv.Parse("value", func(value string) (string, error) {
				return strings.ToUpper(value), nil
			}),
			want: "PRODUCTION",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv("KOANFENV_VALUE", tt.value)
			config := koanf.New(".")

			err := config.Load(koanfenv.Provider(".", koanfenv.Map{
				"KOANFENV_VALUE": tt.mapping,
			}), nil)

			must.NoError(t, err)
			test.Eq(t, tt.want, config.Get("value"))
		})
	}
}

func TestLoadOverridesEarlierValuesOnlyForSetVariables(t *testing.T) {
	t.Setenv("KOANFENV_PORT", "9090")
	unsetenv(t, "KOANFENV_MISSING_HOST")

	config := koanf.New(".")
	must.NoError(t, config.Set("server.port", 8080))
	must.NoError(t, config.Set("server.host", "localhost"))

	err := config.Load(koanfenv.Provider(".", koanfenv.Map{
		"KOANFENV_PORT":         koanfenv.Int("server.port"),
		"KOANFENV_MISSING_HOST": koanfenv.String("server.host"),
	}), nil)

	must.NoError(t, err)
	test.EqOp(t, 9090, config.Int("server.port"))
	test.EqOp(t, "localhost", config.String("server.host"))
}

var builtInDecodeFailures = []struct {
	name       string
	value      string
	mapping    koanfenv.Mapping
	wantCause  error
	wantReason string
}{
	{
		name:       "Bool",
		value:      "secret-bool",
		mapping:    koanfenv.Bool("server.value"),
		wantCause:  strconv.ErrSyntax,
		wantReason: "invalid syntax",
	},
	{
		name:       "Int syntax",
		value:      "secret-int",
		mapping:    koanfenv.Int("server.value"),
		wantCause:  strconv.ErrSyntax,
		wantReason: "invalid syntax",
	},
	{
		name:       "Int range",
		value:      "98765432109876543210987654321",
		mapping:    koanfenv.Int("server.value"),
		wantCause:  strconv.ErrRange,
		wantReason: "value out of range",
	},
	{
		name:       "Float64 syntax",
		value:      "secret-float",
		mapping:    koanfenv.Float64("server.value"),
		wantCause:  strconv.ErrSyntax,
		wantReason: "invalid syntax",
	},
	{
		name:       "Float64 range",
		value:      "1e98765",
		mapping:    koanfenv.Float64("server.value"),
		wantCause:  strconv.ErrRange,
		wantReason: "value out of range",
	},
	{
		name:       "Duration",
		value:      "secret-duration",
		mapping:    koanfenv.Duration("server.value"),
		wantCause:  koanfenv.ErrInvalidDuration,
		wantReason: "invalid duration",
	},
}

func readFailingValue(t *testing.T, value string, mapping koanfenv.Mapping) error {
	t.Helper()
	t.Setenv("KOANFENV_VALUE", value)

	_, err := koanfenv.Provider(".", koanfenv.Map{"KOANFENV_VALUE": mapping}).Read()
	must.Error(t, err)
	return err
}

type logOpaqueError interface {
	error
	LogOpaque() bool
}

func TestBuiltInDecodeErrorsIncludeCauseButNotRawValueInMessage(t *testing.T) {
	for _, tt := range builtInDecodeFailures {
		t.Run(tt.name, func(t *testing.T) {
			err := readFailingValue(t, tt.value, tt.mapping)

			test.EqError(t, err, `koanfenv: cannot decode environment variable "KOANFENV_VALUE" for `+
				`config path "server.value": `+tt.wantReason)
			test.StrNotContains(t, err.Error(), tt.value)
		})
	}
}

func TestBuiltInDecodeErrorsAreNotLogOpaque(t *testing.T) {
	for _, tt := range builtInDecodeFailures {
		t.Run(tt.name, func(t *testing.T) {
			err := readFailingValue(t, tt.value, tt.mapping)

			opaque, ok := errors.AsType[logOpaqueError](err)
			must.True(t, ok)
			test.False(t, opaque.LogOpaque())
		})
	}
}

func TestBuiltInDecodeErrorsWrapComparableCause(t *testing.T) {
	for _, tt := range builtInDecodeFailures {
		t.Run(tt.name, func(t *testing.T) {
			err := readFailingValue(t, tt.value, tt.mapping)

			test.ErrorIs(t, err, tt.wantCause)
		})
	}
}

func TestDecodeErrorExposesNameAndPathInFields(t *testing.T) {
	err := readFailingValue(t, "secret", koanfenv.Int("server.port"))

	decodeErr, ok := errors.AsType[*koanfenv.DecodeError](err)
	must.True(t, ok)
	test.EqOp(t, "KOANFENV_VALUE", decodeErr.Name)
	test.EqOp(t, "server.port", decodeErr.Path)
}

func TestCustomParseDecodeErrorKeepsCauseOutOfMessageAndIsLogOpaque(t *testing.T) {
	parseErr := errors.New("custom parse failure quoting secret-value")
	err := readFailingValue(t, "secret-value", koanfenv.Parse("server.value", func(string) (int, error) {
		return 0, parseErr
	}))

	test.ErrorIs(t, err, parseErr)
	test.EqError(t, err, `koanfenv: cannot decode environment variable "KOANFENV_VALUE" for config `+
		`path "server.value"`)

	opaque, ok := errors.AsType[logOpaqueError](err)
	must.True(t, ok)
	test.True(t, opaque.LogOpaque())
}

func TestReadReportsEveryFailingVariableInNameOrder(t *testing.T) {
	t.Setenv("KOANFENV_A_PORT", "not-a-number")
	t.Setenv("KOANFENV_B_HOST", "localhost")
	t.Setenv("KOANFENV_C_TIMEOUT", "soon")

	_, err := koanfenv.Provider(".", koanfenv.Map{
		"KOANFENV_C_TIMEOUT": koanfenv.Duration("server.timeout"),
		"KOANFENV_B_HOST":    koanfenv.String("server.host"),
		"KOANFENV_A_PORT":    koanfenv.Int("server.port"),
	}).Read()

	test.EqError(t, err, `koanfenv: cannot decode environment variable "KOANFENV_A_PORT" for config `+
		`path "server.port": invalid syntax`+"\n"+
		`koanfenv: cannot decode environment variable "KOANFENV_C_TIMEOUT" for config path `+
		`"server.timeout": invalid duration`)

	firstErr, ok := errors.AsType[*koanfenv.DecodeError](err)
	must.True(t, ok)
	test.EqOp(t, "KOANFENV_A_PORT", firstErr.Name)

	test.ErrorIs(t, err, strconv.ErrSyntax)
	test.ErrorIs(t, err, koanfenv.ErrInvalidDuration)
}

func TestLoadKeepsEarlierValueWhenDecodingFails(t *testing.T) {
	t.Setenv("KOANFENV_PORT", "not-a-number")

	config := koanf.New(".")
	must.NoError(t, config.Set("server.port", 8080))

	err := config.Load(koanfenv.Provider(".", koanfenv.Map{
		"KOANFENV_PORT": koanfenv.Int("server.port"),
	}), nil)

	must.Error(t, err)
	test.EqOp(t, 8080, config.Int("server.port"))
}

func TestReadRejectsInvalidMappings(t *testing.T) {
	tests := []struct {
		name    string
		mapping koanfenv.Map
		wantErr string
	}{
		{
			name:    "empty variable name",
			mapping: koanfenv.Map{"": koanfenv.String("app.value")},
			wantErr: "koanfenv: environment variable name is empty",
		},
		{
			name:    "variable name containing '='",
			mapping: koanfenv.Map{"KOANFENV=VALUE": koanfenv.String("app.value")},
			wantErr: `koanfenv: environment variable name "KOANFENV=VALUE" contains '=' or a NUL ` +
				`byte, so it can never be set`,
		},
		{
			name:    "variable name containing a NUL byte",
			mapping: koanfenv.Map{"KOANFENV\x00VALUE": koanfenv.String("app.value")},
			wantErr: `koanfenv: environment variable name "KOANFENV\x00VALUE" contains '=' or a NUL ` +
				`byte, so it can never be set`,
		},
		{
			name:    "empty config path",
			mapping: koanfenv.Map{"KOANFENV_VALUE": koanfenv.String("")},
			wantErr: `koanfenv: config path for environment variable "KOANFENV_VALUE" is empty`,
		},
		{
			name:    "empty path segment",
			mapping: koanfenv.Map{"KOANFENV_VALUE": koanfenv.String("app..value")},
			wantErr: `koanfenv: config path "app..value" for environment variable ` +
				`"KOANFENV_VALUE" has an empty segment`,
		},
		{
			name:    "zero Mapping is reported as an empty config path",
			mapping: koanfenv.Map{"KOANFENV_VALUE": koanfenv.Mapping{}},
			wantErr: `koanfenv: config path for environment variable "KOANFENV_VALUE" is empty`,
		},
		{
			name:    "nil parse function",
			mapping: koanfenv.Map{"KOANFENV_VALUE": koanfenv.Parse[int]("app.value", nil)},
			wantErr: `koanfenv: decoder for environment variable "KOANFENV_VALUE" is nil`,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := koanfenv.Provider(".", tt.mapping).Read()

			test.EqError(t, err, tt.wantErr)
		})
	}
}

func TestReadRejectsOnlyPathsThatOverlapOnWholeSegments(t *testing.T) {
	const overlapErr = `koanfenv: config paths for environment variables "KOANFENV_FIRST" and ` +
		`"KOANFENV_SECOND" overlap`

	tests := []struct {
		name        string
		delim       string
		first       string
		second      string
		wantOverlap bool
	}{
		{name: "same path", delim: ".", first: "db.host", second: "db.host", wantOverlap: true},
		{name: "parent and child", delim: ".", first: "db", second: "db.host", wantOverlap: true},
		{name: "siblings", delim: ".", first: "db.host", second: "db.port", wantOverlap: false},
		{
			name:        "one segment is a prefix of the other",
			delim:       ".",
			first:       "app",
			second:      "application",
			wantOverlap: false,
		},
		{name: "multi-char delimiter", delim: "::", first: "db", second: "db::host", wantOverlap: true},
		{name: "no delimiter", delim: "", first: "db", second: "db.host", wantOverlap: false},
		{name: "no delimiter, same path", delim: "", first: "db.host", second: "db.host", wantOverlap: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := koanfenv.Provider(tt.delim, koanfenv.Map{
				"KOANFENV_FIRST":  koanfenv.String(tt.first),
				"KOANFENV_SECOND": koanfenv.String(tt.second),
			}).Read()

			if tt.wantOverlap {
				test.EqError(t, err, overlapErr)
			} else {
				test.NoError(t, err)
			}
		})
	}
}

func TestReadNestsPathsByDelimiter(t *testing.T) {
	t.Setenv("KOANFENV_HOST", "localhost")
	t.Setenv("KOANFENV_PORT", "8080")

	tests := []struct {
		name  string
		delim string
		host  string
		port  string
		want  map[string]any
	}{
		{
			name:  "dot",
			delim: ".",
			host:  "server.host",
			port:  "server.port",
			want:  map[string]any{"server": map[string]any{"host": "localhost", "port": 8080}},
		},
		{
			name:  "underscore treats dots as part of a key",
			delim: "_",
			host:  "server.tls_host",
			port:  "server.tls_port",
			want:  map[string]any{"server.tls": map[string]any{"host": "localhost", "port": 8080}},
		},
		{
			name:  "multi-char",
			delim: "::",
			host:  "server::host",
			port:  "server::port",
			want:  map[string]any{"server": map[string]any{"host": "localhost", "port": 8080}},
		},
		{
			name:  "empty uses paths as flat keys",
			delim: "",
			host:  "server.host",
			port:  "server..port",
			want:  map[string]any{"server.host": "localhost", "server..port": 8080},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := koanfenv.Provider(tt.delim, koanfenv.Map{
				"KOANFENV_HOST": koanfenv.String(tt.host),
				"KOANFENV_PORT": koanfenv.Int(tt.port),
			}).Read()

			must.NoError(t, err)
			test.Eq(t, tt.want, got)
		})
	}
}

func TestReadRejectsEmptySegmentForMultiCharDelimiter(t *testing.T) {
	_, err := koanfenv.Provider("::", koanfenv.Map{
		"KOANFENV_VALUE": koanfenv.String("app::::value"),
	}).Read()

	test.EqError(t, err, `koanfenv: config path "app::::value" for environment variable `+
		`"KOANFENV_VALUE" has an empty segment`)
}

func TestProviderIgnoresLaterChangesToMappings(t *testing.T) {
	t.Setenv("KOANFENV_FIRST", "first")
	t.Setenv("KOANFENV_SECOND", "second")

	mapping := koanfenv.Map{
		"KOANFENV_FIRST": koanfenv.String("value"),
	}

	provider := koanfenv.Provider(".", mapping)
	mapping["KOANFENV_FIRST"] = koanfenv.String("changed")
	mapping["KOANFENV_SECOND"] = koanfenv.String("second")

	got, err := provider.Read()

	must.NoError(t, err)
	test.Eq(t, map[string]any{"value": "first"}, got)
}

func TestReadUsesEnvironmentAtTimeOfEachCall(t *testing.T) {
	provider := koanfenv.Provider(".", koanfenv.Map{
		"KOANFENV_VALUE": koanfenv.String("value"),
	})

	t.Setenv("KOANFENV_VALUE", "first")
	first, err := provider.Read()
	must.NoError(t, err)

	t.Setenv("KOANFENV_VALUE", "second")
	second, err := provider.Read()
	must.NoError(t, err)

	test.Eq(t, map[string]any{"value": "first"}, first)
	test.Eq(t, map[string]any{"value": "second"}, second)
}

func TestReadBytesIsUnsupported(t *testing.T) {
	got, err := koanfenv.Provider(".", nil).ReadBytes()

	test.EqError(t, err, "koanfenv: byte reads are not supported")
	test.Nil(t, got)
}

func ExampleProvider() {
	defer setenv("KOANFENV_EXAMPLE_ADDRESS", "localhost")()
	defer setenv("KOANFENV_EXAMPLE_PORT", "8080")()

	config := koanf.New(".")
	err := config.Load(koanfenv.Provider(config.Delim(), koanfenv.Map{
		"KOANFENV_EXAMPLE_ADDRESS": koanfenv.String("server.address"),
		"KOANFENV_EXAMPLE_PORT":    koanfenv.Int("server.port"),
	}), nil)
	if err != nil {
		panic(err)
	}

	fmt.Println(config.String("server.address"), config.Int("server.port"))

	// Output:
	// localhost 8080
}

func setenv(name string, value string) func() {
	previous, exists := os.LookupEnv(name)
	if err := os.Setenv(name, value); err != nil {
		panic(err)
	}

	return func() {
		if exists {
			if err := os.Setenv(name, previous); err != nil {
				panic(err)
			}
			return
		}
		if err := os.Unsetenv(name); err != nil {
			panic(err)
		}
	}
}

// unsetenv unsets name for the rest of the test. t.Setenv records the original value so it's
// restored afterwards.
func unsetenv(t *testing.T, name string) {
	t.Helper()
	t.Setenv(name, "")
	must.NoError(t, os.Unsetenv(name))
}
