# One-week Go plan

Seven small exercises based on SafeShip. Each day has a file with `TODO`s and a
test file. Your job is to make the tests pass. They fail until you do the work.

Try each day properly before opening `solutions/`.

## Setup (once, in an Ubuntu terminal)

SafeShip uses Go 1.26 to match Kubebuilder 4.16. This installs it in your home
folder, so it needs no administrator password.

```bash
cd ~
curl -fLO https://go.dev/dl/go1.26.12.linux-amd64.tar.gz
echo "625e6b3f7170876645a980a9c5813c1bba8b3182ba2d06f002b8dcbb599b9f1f  go1.26.12.linux-amd64.tar.gz" | sha256sum -c
mkdir -p ~/.local
tar -C ~/.local -xzf go1.26.12.linux-amd64.tar.gz
echo 'export PATH="$HOME/.local/go/bin:$PATH"' >> ~/.bashrc
source ~/.bashrc
go version
```

Stop if the checksum line does not say `OK`.

## Daily routine

```bash
cd /mnt/c/Projects/SafeShip/docs/go-week
go test ./day1       # change the number each day
gofmt -w day1        # format your code
go vet ./day1        # find common mistakes
```

## The days

| Day | Learn | Read first | Used later for |
|---|---|---|---|
| 1 | Functions, types, two return values | [Tour: Basics](https://go.dev/tour/basics/1) | Error rate |
| 2 | Structs, slices, maps | [Tour: More types](https://go.dev/tour/moretypes/1) | Traffic steps |
| 3 | Errors and table tests | [Working with errors](https://go.dev/blog/go1.13-errors) | Checking a SafeRelease |
| 4 | Interfaces and fakes | [Tour: Methods](https://go.dev/tour/methods/1) | Testing without Prometheus |
| 5 | HTTP, JSON, context | [JSON and Go](https://go.dev/blog/json) | Prometheus client |
| 6 | Goroutines, channels, select | [Tour: Concurrency](https://go.dev/tour/concurrency/1) | Understanding controllers |
| 7 | Everything together | Your own days 1 to 6 | Health decision |

On day 3, also add the two missing test cases marked `TODO` in the test file.

## Coming from Python

| Python | Go |
|---|---|
| `raise` and `except` | Return an `error` and check `if err != nil` |
| `None` | `nil`, but only for pointers, maps, slices, interfaces, channels and functions |
| `dict["missing"]` raises an error | `m["missing"]` gives a zero value; use `v, ok := m[key]` |
| `7 / 2` is `3.5` | `7 / 2` is `3`; convert with `float64(7) / 2` |
| `with open(...)` | `defer file.Close()` |
| Duck typing | Interfaces, checked by the compiler |

## Check yourself

After each day, answer out loud:

1. Why does `ErrorRate` return two values instead of just `0`?
2. What happens if you write to a map that was never created with `make`?
3. Why use `%w` instead of `%v` when wrapping an error?
4. Why does `ErrorRateIncrease` accept an interface and not `FakeSource`?
5. What could happen to a controller if a Prometheus call had no timeout?
6. What is a goroutine leak, and which line in day 6 prevents one?
7. Why must "not enough data" be different from "pass"?
