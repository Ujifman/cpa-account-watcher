# Contributing

The Go package, its tests and the embedded interface live in `src/`. Run `go vet ./...` and `go test -race ./...` from the repository root with Go 1.26 and a C compiler.

Use [the build instructions](README.md#build-and-release) before opening a pull request. The Docker build runs `go vet`, race-enabled Go tests and an offline integration test with CPA v8.1.20. It installs the ZIP through a local plugin store and exercises alerts and PNG reports.

- Include a regression test and update the relevant [OpenSpec requirements](https://github.com/Ujifman/cpa-account-watcher/tree/HEAD/openspec/specs/) for behavior changes.
- Update all seven translations for new interface strings. Run the Chrome test and check narrow screens.
- Use synthetic credentials and reserved example domains in fixtures. Remove credentials, account names and private addresses from logs and screenshots.
- Describe the affected versions, architecture, expected behavior, reproduction steps and checks performed.

Report vulnerabilities privately as described in [SECURITY.md](SECURITY.md).

## PNG fonts

The compiled plugin includes small static subsets of Noto Sans. After changing notification text in `src/language.go`, run the Go tests to check glyph coverage. To rebuild the subsets, download the variable TTF files from [SC](https://github.com/google/fonts/tree/main/ofl/notosanssc), [TC](https://github.com/google/fonts/tree/main/ofl/notosanstc) and [KR](https://github.com/google/fonts/tree/main/ofl/notosanskr) into one directory. Keep their original names, including `[wght]`. The script checks source hashes. Use Python with `fonttools==4.69.1`.

```sh
python tools/subset_fonts.py /path/to/fonts
```

Include the [SIL Open Font License](OFL.txt) with redistributed subsets.
