// Package koanfenv provides an allow-listed environment provider for Koanf.
package koanfenv

import (
	"errors"
	"fmt"
	stdmaps "maps"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/knadh/koanf/maps"
	"github.com/knadh/koanf/v2"
)

// Map maps environment variable names to configuration values.
type Map map[string]Mapping

// Mapping describes how an environment variable maps to a configuration path. Mappings are
// constructed with String, Bool, Int, Float64, Duration, or Parse.
type Mapping struct {
	path        string
	decode      func(string) (any, error)
	causeIsSafe bool
}

// Env is an allow-listed environment provider for Koanf.
type Env struct {
	delim      string
	mappings   Map
	mappingErr error
}

var _ koanf.Provider = (*Env)(nil)

// ErrInvalidDuration is the cause of a DecodeError from a Duration mapping. It replaces the error
// from time.ParseDuration, which quotes the raw value. Its message has no "koanfenv:" prefix
// because it's appended to the DecodeError's message, which already has one.
var ErrInvalidDuration = errors.New("invalid duration")

// Provider returns an environment provider for mappings. The mappings are copied, so changing the
// map afterwards has no effect on the provider.
//
// Pass the koanf instance's delimiter as delim, e.g. config.Delim(). Each config path is split on
// delim into nested keys, so "server.port" with delim "." sets the key "port" inside "server". If
// delim is "", paths are used as-is and are not nested.
func Provider(delim string, mappings Map) *Env {
	cloned := make(Map, len(mappings))
	stdmaps.Copy(cloned, mappings)

	return &Env{
		delim:      delim,
		mappings:   cloned,
		mappingErr: validate(delim, cloned),
	}
}

// String maps path to a string value.
func String(path string) Mapping {
	return Mapping{
		path: path,
		decode: func(value string) (any, error) {
			return value, nil
		},
	}
}

// Bool maps path to a boolean value. A DecodeError from it wraps strconv.ErrSyntax.
func Bool(path string) Mapping {
	return withSafeCause(Parse(path, withoutNumErrorValue(strconv.ParseBool)))
}

// Int maps path to an integer value. A DecodeError from it wraps strconv.ErrSyntax or
// strconv.ErrRange.
func Int(path string) Mapping {
	return withSafeCause(Parse(path, withoutNumErrorValue(strconv.Atoi)))
}

// Float64 maps path to a 64-bit floating-point value. A DecodeError from it wraps
// strconv.ErrSyntax or strconv.ErrRange.
func Float64(path string) Mapping {
	return withSafeCause(Parse(path, withoutNumErrorValue(func(value string) (float64, error) {
		return strconv.ParseFloat(value, 64)
	})))
}

// Duration maps path to a time.Duration value. A DecodeError from it wraps ErrInvalidDuration.
func Duration(path string) Mapping {
	return withSafeCause(Parse(path, func(value string) (time.Duration, error) {
		duration, err := time.ParseDuration(value)
		if err != nil {
			return 0, ErrInvalidDuration
		}
		return duration, nil
	}))
}

// Parse maps path to a value decoded by parse.
//
// If parse returns an error, Read reports a DecodeError with that error as its cause. The cause
// is reachable with errors.Unwrap, errors.Is, and errors.As, but because it may quote the value,
// it's left out of the DecodeError's message and DecodeError.LogOpaque returns true. That only
// hides the cause from loggers that honour LogOpaque, so if the value may be secret, don't include
// it in the error that parse returns.
func Parse[T any](path string, parse func(string) (T, error)) Mapping {
	if parse == nil {
		return Mapping{path: path}
	}

	return Mapping{
		path: path,
		decode: func(value string) (any, error) {
			return parse(value)
		},
	}
}

// Read reads the mapped environment variables into a nested configuration map. Unset variables are
// skipped. Variables that are set but empty are decoded like any other value: String sets an empty
// string, Bool, Int, Float64, and Duration fail to decode, and a Parse function decides for itself.
//
// If any values fail to decode, Read returns errors.Join of one *DecodeError per failing variable,
// in variable name order, even when only one fails. errors.As finds the first DecodeError, and
// errors.Is matches the cause of any of them.
func (e *Env) Read() (map[string]any, error) {
	if e.mappingErr != nil {
		return nil, e.mappingErr
	}

	names := sortedNames(e.mappings)
	values := make(map[string]any, len(names))
	var decodeErrs []error
	for _, name := range names {
		value, exists := os.LookupEnv(name)
		if !exists {
			continue
		}

		mapping := e.mappings[name]
		decoded, err := mapping.decode(value)
		if err != nil {
			decodeErrs = append(decodeErrs, &DecodeError{
				Name:        name,
				Path:        mapping.path,
				cause:       err,
				causeIsSafe: mapping.causeIsSafe,
			})
			continue
		}
		values[mapping.path] = decoded
	}

	if err := errors.Join(decodeErrs...); err != nil {
		return nil, err
	}

	if e.delim == "" {
		return values, nil
	}
	return maps.Unflatten(values, e.delim), nil
}

// ReadBytes is not supported by the environment provider.
func (e *Env) ReadBytes() ([]byte, error) {
	return nil, errors.New("koanfenv: byte reads are not supported")
}

// DecodeError reports an environment variable whose value failed to decode. Its message never
// includes the value, which may be secret.
//
// The built-in mappings' causes never quote the value, so their DecodeErrors say why decoding
// failed. A Parse mapping's cause may quote the value, so its DecodeError is opaque: the cause is
// left out of the message and LogOpaque returns true.
type DecodeError struct {
	// Name is the environment variable's name.
	Name string
	// Path is the config path the variable maps to.
	Path        string
	cause       error
	causeIsSafe bool
}

// Error returns a message naming the variable and config path. For the built-in mappings, it ends
// with the cause, e.g. `...for config path "server.port": invalid syntax`.
func (e *DecodeError) Error() string {
	message := fmt.Sprintf("koanfenv: cannot decode environment variable %q for config path %q", e.Name, e.Path)
	if e.causeIsSafe {
		return message + ": " + e.cause.Error()
	}
	return message
}

// Unwrap returns the error from the mapping's parse function.
func (e *DecodeError) Unwrap() error {
	return e.cause
}

// LogOpaque tells structured error loggers that honour it whether to leave the cause out. It's
// true for Parse mappings, whose cause may include the value, and false for the built-in mappings.
func (e *DecodeError) LogOpaque() bool {
	return !e.causeIsSafe
}

// withSafeCause must only wrap mappings whose parse errors never quote the value.
func withSafeCause(mapping Mapping) Mapping {
	mapping.causeIsSafe = true
	return mapping
}

// withoutNumErrorValue replaces a *strconv.NumError, whose message quotes the value, with the
// sentinel error it wraps.
func withoutNumErrorValue[T any](parse func(string) (T, error)) func(string) (T, error) {
	return func(value string) (T, error) {
		parsed, err := parse(value)
		if numErr, ok := errors.AsType[*strconv.NumError](err); ok {
			return parsed, numErr.Err
		}
		return parsed, err
	}
}

func validate(delim string, mappings Map) error {
	names := sortedNames(mappings)
	paths := make(map[string][]string, len(names))

	for _, name := range names {
		mapping := mappings[name]
		if name == "" {
			return errors.New("koanfenv: environment variable name is empty")
		}
		if strings.ContainsAny(name, "=\x00") {
			return fmt.Errorf("koanfenv: environment variable name %q contains '=' or a NUL byte, so it can never be set", name)
		}
		if mapping.path == "" {
			return fmt.Errorf("koanfenv: config path for environment variable %q is empty", name)
		}
		if mapping.decode == nil {
			return fmt.Errorf("koanfenv: decoder for environment variable %q is nil", name)
		}

		parts := splitPath(mapping.path, delim)
		if slices.Contains(parts, "") {
			return fmt.Errorf("koanfenv: config path %q for environment variable %q has an empty segment", mapping.path, name)
		}
		paths[name] = parts
	}

	for index, name := range names {
		for _, other := range names[index+1:] {
			if pathsOverlap(paths[name], paths[other]) {
				return fmt.Errorf("koanfenv: config paths for environment variables %q and %q overlap", name, other)
			}
		}
	}

	return nil
}

func sortedNames(mappings Map) []string {
	names := make([]string, 0, len(mappings))
	for name := range mappings {
		names = append(names, name)
	}
	slices.Sort(names)
	return names
}

func splitPath(path string, delim string) []string {
	if delim == "" {
		return []string{path}
	}
	return strings.Split(path, delim)
}

func pathsOverlap(left []string, right []string) bool {
	limit := min(len(left), len(right))
	return slices.Equal(left[:limit], right[:limit])
}
