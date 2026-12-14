# koanfenv

An allow-listed environment variable provider for [koanf](https://github.com/knadh/koanf).

koanf's built-in env provider works by taking every variable with a given prefix and transforming
its name into a config path. That's handy, but it's easy to pick up variables you didn't mean to,
and the values all come through as strings. With `koanfenv`, you explicitly map each environment
variable to a config path and a type instead.

## Installation

```sh
go get github.com/seeruk/koanfenv
```

```go
import "github.com/seeruk/koanfenv"
```

Requires Go 1.26 or later.

## Basic Usage

```go
package main

import (
	"log"

	"github.com/knadh/koanf/v2"
	"github.com/seeruk/koanfenv"
)

func main() {
	config := koanf.New(".")

	err := config.Load(koanfenv.Provider(config.Delim(), koanfenv.Map{
		"APP_LOGGER_LEVEL":      koanfenv.String("logger.level"),
		"APP_GRPC_ADDRESS":      koanfenv.String("grpc.address"),
		"APP_GRPC_UNARYTIMEOUT": koanfenv.Duration("grpc.unaryTimeout"),
		"APP_DEBUG":             koanfenv.Bool("debug"),
	}), nil)
	if err != nil {
		log.Fatal(err)
	}
}
```

The first argument to `Provider` is the delimiter used to split config paths into nested keys.
Pass your koanf instance's delimiter with `config.Delim()`, so `grpc.address` above ends up as the
key `address` inside `grpc`. If you pass `""`, paths are used as-is and aren't nested.

The map is copied when you call `Provider`, so changing it afterwards has no effect.

## Mappings

There are built-in mappings for `String`, `Bool`, `Int`, `Float64`, and `Duration`. For anything
else, you can use `Parse` with your own parse function:

```go
parseLevel := func(value string) (slog.Level, error) {
	var level slog.Level
	err := level.UnmarshalText([]byte(value))
	return level, err
}

mappings := koanfenv.Map{
	"APP_LOGGER_LEVEL": koanfenv.Parse("logger.level", parseLevel),
}
```

### Comma-separated lists

`Parse` also covers lists. This splits on commas, trims spaces, and drops empty items:

```go
parseList := func(value string) ([]string, error) {
	var items []string
	for item := range strings.SplitSeq(value, ",") {
		if item = strings.TrimSpace(item); item != "" {
			items = append(items, item)
		}
	}
	return items, nil
}

mappings := koanfenv.Map{
	"APP_HTTP_ALLOWEDORIGINS": koanfenv.Parse("http.allowedOrigins", parseList),
}
```

This accepts a set-but-empty variable and sets an empty list, overriding any list loaded earlier.
If an empty variable shouldn't override earlier config, return an error for `""` instead. The load
then fails and the earlier list is kept, rather than being silently cleared.

## Behaviour

* Unset variables are skipped, so they won't override values loaded earlier (e.g. from a file).
* Variables that are set but empty (e.g. `APP_PORT=`) are _not_ skipped. A `String` mapping sets
  an empty string, and `Bool`, `Int`, `Float64`, and `Duration` mappings fail to parse. A `Parse`
  function decides for itself: it gets `""` like any other value. Unset the variable instead if you
  want earlier values to be kept.
* Mappings are validated when the provider is read. Empty names, names containing `=` or a NUL
  byte (which can never be set), empty paths, empty path segments (e.g. `db..host`), and
  overlapping paths are rejected. Paths overlap when one is the same as, or
  nested inside, another: `db` and `db.host` overlap, but `app` and `application` don't.

## Errors

If any values fail to parse, `Read` (and so `koanf.Load`) returns an error that joins one
`*koanfenv.DecodeError` per failing variable, in variable name order, using `errors.Join`. It's
joined even when only one variable fails, so use `errors.As` (or `errors.AsType`) rather than a
type assertion. `errors.As` finds the first `DecodeError`, which has the variable name and path:

```go
if decodeErr, ok := errors.AsType[*koanfenv.DecodeError](err); ok {
	log.Printf("invalid value for %s (config path %s)", decodeErr.Name, decodeErr.Path)
}
```

`errors.Is` matches the cause of any of the joined errors. To go through every failing variable,
unwrap the joined error:

```go
if joined, ok := err.(interface{ Unwrap() []error }); ok {
	for _, decodeErr := range joined.Unwrap() {
		log.Print(decodeErr)
	}
}
```

A `DecodeError`'s message names the variable and config path but never the value, because
environment variables often hold secrets. The built-in mappings' causes never include the value
either, so they're added to the message to say why parsing failed:

```text
koanfenv: cannot decode environment variable "APP_PORT" for config path "server.port": invalid syntax
```

`Bool`, `Int`, and `Float64` wrap `strconv.ErrSyntax` or `strconv.ErrRange`, and `Duration` wraps
`koanfenv.ErrInvalidDuration`.

A custom `Parse` function's error may quote the value, so it's kept as the cause (reachable with
`errors.Unwrap`, `errors.Is`, and `errors.As`) but left out of the message. `DecodeError` also has a
`LogOpaque` method, which returns `true` for `Parse` mappings, to tell structured error loggers not
to log the cause. Only loggers that honour it will hide it, so if a value may be secret, don't put
it in the error your parse function returns.

## License

MIT, see [LICENSE](LICENSE).
