package koanfenv_test

import (
	"errors"
	"fmt"
	"log/slog"
	"strings"

	"github.com/knadh/koanf/v2"
	"github.com/seeruk/koanfenv"
)

func ExampleParse() {
	defer setenv("KOANFENV_EXAMPLE_LOG_LEVEL", "debug")()

	// Parse accepts any function that turns a string into a value, so custom types are easy to
	// support.
	parseLevel := func(value string) (slog.Level, error) {
		var level slog.Level
		err := level.UnmarshalText([]byte(value))
		return level, err
	}

	config := koanf.New(".")
	err := config.Load(koanfenv.Provider(config.Delim(), koanfenv.Map{
		"KOANFENV_EXAMPLE_LOG_LEVEL": koanfenv.Parse("logger.level", parseLevel),
	}), nil)
	if err != nil {
		panic(err)
	}

	level := config.Get("logger.level").(slog.Level)
	fmt.Println(level, level == slog.LevelDebug)

	// Output:
	// DEBUG true
}

func ExampleProvider_layering() {
	defer setenv("KOANFENV_EXAMPLE_PORT", "8443")()

	// Values loaded earlier, e.g. from a config file.
	config := koanf.New(".")
	if err := config.Set("server.address", "0.0.0.0"); err != nil {
		panic(err)
	}
	if err := config.Set("server.port", 8080); err != nil {
		panic(err)
	}

	// Only variables that are set override earlier values. KOANFENV_EXAMPLE_ADDRESS isn't set, so
	// server.address is left alone.
	err := config.Load(koanfenv.Provider(config.Delim(), koanfenv.Map{
		"KOANFENV_EXAMPLE_ADDRESS": koanfenv.String("server.address"),
		"KOANFENV_EXAMPLE_PORT":    koanfenv.Int("server.port"),
	}), nil)
	if err != nil {
		panic(err)
	}

	fmt.Println(config.String("server.address"), config.Int("server.port"))

	// Output:
	// 0.0.0.0 8443
}

func ExampleProvider_invalidValues() {
	defer setenv("KOANFENV_EXAMPLE_TIMEOUT", "soon")()
	defer setenv("KOANFENV_EXAMPLE_LOG_LEVEL", "loud")()

	parseLevel := func(value string) (slog.Level, error) {
		var level slog.Level
		err := level.UnmarshalText([]byte(value))
		return level, err
	}

	config := koanf.New(".")
	err := config.Load(koanfenv.Provider(config.Delim(), koanfenv.Map{
		"KOANFENV_EXAMPLE_TIMEOUT":   koanfenv.Duration("server.timeout"),
		"KOANFENV_EXAMPLE_LOG_LEVEL": koanfenv.Parse("logger.level", parseLevel),
	}), nil)

	// Every failing variable is reported, in name order, and no message includes the value. The
	// built-in Duration mapping says why it failed. The custom parse function's error quotes the
	// value, so it's left out of the message.
	fmt.Println(err)

	// errors.As finds the first DecodeError, and errors.Is matches the cause of any of them.
	if decodeErr, ok := errors.AsType[*koanfenv.DecodeError](err); ok {
		fmt.Println(decodeErr.Name, decodeErr.Path)
	}
	fmt.Println(errors.Is(err, koanfenv.ErrInvalidDuration))

	// Output:
	// koanfenv: cannot decode environment variable "KOANFENV_EXAMPLE_LOG_LEVEL" for config path "logger.level"
	// koanfenv: cannot decode environment variable "KOANFENV_EXAMPLE_TIMEOUT" for config path "server.timeout": invalid duration
	// KOANFENV_EXAMPLE_LOG_LEVEL logger.level
	// true
}

func ExampleParse_commaSeparatedList() {
	defer setenv("KOANFENV_EXAMPLE_ORIGINS", "https://a.example, https://b.example")()

	parseList := func(value string) ([]string, error) {
		var items []string
		for item := range strings.SplitSeq(value, ",") {
			if item = strings.TrimSpace(item); item != "" {
				items = append(items, item)
			}
		}
		return items, nil
	}

	config := koanf.New(".")
	err := config.Load(koanfenv.Provider(config.Delim(), koanfenv.Map{
		"KOANFENV_EXAMPLE_ORIGINS": koanfenv.Parse("http.allowedOrigins", parseList),
	}), nil)
	if err != nil {
		panic(err)
	}

	fmt.Printf("%q\n", config.Strings("http.allowedOrigins"))

	// Output:
	// ["https://a.example" "https://b.example"]
}
