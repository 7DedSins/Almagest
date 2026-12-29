package main

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"

	"github.com/7DedSins/Almagest/server/internal/config"
	"github.com/7DedSins/Almagest/server/internal/library"
	"github.com/7DedSins/Almagest/server/internal/store"
)

const scanUsage = "usage: almagest scan [library or folder] [--files] [--books] [--accept number]"

const noLibraries = `There are no libraries in the settings yet. Example of a settings file:

libraries:
  - id: novels
    kind: ebooks
    folders:
      - /library/Novels

Save it, set ALMAGEST_CONFIG to its full path, restart the server, and run this command again.`

// scanCommand is "almagest scan". It is a second program beside the server and uses the same database. The result is the exit code:
// 0 is fine, 1 failed, 2 is a mistake in the words after "scan", and 3 means that a result is suspect and somebody should look.
func scanCommand(args []string, out, errOut io.Writer) int {
	options, err := scanArguments(args)

	if err != nil {
		scanError(errOut, err)
		fmt.Fprintln(errOut, scanUsage)

		return 2
	}

	cfg, err := config.Load()

	if err != nil {
		return scanError(errOut, err)
	}

	if len(cfg.Libraries) == 0 {
		fmt.Fprintln(errOut, noLibraries)

		return 1
	}

	// Ctrl+C and SIGTERM both cancel a scan in progress.
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	// The first Ctrl+C cancels. The second can exit immediately.
	stopAfterSignal := context.AfterFunc(ctx, stop)
	defer stopAfterSignal()

	db, _, err := store.Open(cfg.DataDir)

	if err != nil {
		return scanError(errOut, err)
	}

	defer db.Close()

	// Only the server upgrades the database. Two programs doing it at the same moment could disturb each other.
	if err := store.Ready(db); err != nil {
		fmt.Fprintln(errOut, "scan: the database is not ready for this version. Start the server once with \"almagest serve\", then try again")

		return 1
	}

	catalog := store.NewCatalog(db)
	service, err := library.New(ctx, cfg, catalog, cfg.DataDir, nil)

	if err != nil {
		return scanError(errOut, err)
	}

	return printScan(ctx, service, catalog, options, out, errOut)
}

// scanOptions holds the request and the two lists that the command can print.
type scanOptions struct {
	request              library.Request
	showFiles, showBooks bool
}

// scanArguments reads the words after "scan" in any order. It gives the request and which lists to print.
func scanArguments(args []string) (scanOptions, error) {
	var options scanOptions

	for len(args) > 0 {
		arg := args[0]
		args = args[1:]
		// "--accept=200" gives flag "--accept" and value "200".
		flag, value, hasValue := strings.Cut(arg, "=")

		switch {
		case arg == "--files":
			if options.showFiles {
				return scanOptions{}, fmt.Errorf("--files can only be given once")
			}

			options.showFiles = true
		case arg == "--books":
			if options.showBooks {
				return scanOptions{}, fmt.Errorf("--books can only be given once")
			}

			options.showBooks = true
		case flag == "--accept":
			if options.request.Accept != 0 {
				return scanOptions{}, fmt.Errorf("--accept can only be given once")
			}

			if !hasValue && len(args) > 0 {
				// For "--accept 200", take 200 from the next argument.
				value = args[0]
				args = args[1:]
			}

			number, err := strconv.Atoi(value)

			if err != nil || number < 1 {
				return scanOptions{}, fmt.Errorf("--accept needs a whole number of at least 1")
			}

			options.request.Accept = number
		case arg == "" || strings.HasPrefix(arg, "-"):
			return scanOptions{}, fmt.Errorf("unknown argument %q", arg)
		default:
			if options.request.ID != "" {
				return scanOptions{}, fmt.Errorf("only one library or folder can be given")
			}

			options.request.ID = arg
		}
	}

	return options, nil
}

// printScan scans and prints each result as soon as it is there, because a slow storage can take minutes.
func printScan(ctx context.Context, service *library.Service, catalog *store.Catalog, options scanOptions, out, errOut io.Writer) int {
	var lastLibrary string
	var failed, suspect bool
	err := service.Scan(ctx, options.request, library.Watch{
		Scanned: func(result library.Result) {
			library.WriteResult(out, result, result.Library.ID != lastLibrary)
			lastLibrary = result.Library.ID

			if result.Err != nil {
				failed = true

				return
			}

			suspect = suspect || result.Report.Suspect

			if options.showFiles {
				files, err := catalog.Files(ctx, result.Folder.ID)

				if err != nil {
					scanError(errOut, err)
					failed = true

					return
				}

				library.WriteFiles(out, files)
			}
		},
		Comparing: library.CompareWriter(out),
		Opening:   library.ProgressWriter(out),
		Opened: func(result library.OpenResult) {
			library.WriteOpened(out, result)

			if result.Err != nil && ctx.Err() == nil {
				failed = true
			}

			if options.showBooks {
				titles, err := catalog.Titles(ctx, result.Folder.ID)

				if err != nil {
					scanError(errOut, err)
					failed = true

					return
				}

				library.WriteTitles(out, titles)
			}
		},
	})

	if err != nil {
		return scanError(errOut, err)
	}

	if failed {
		return 1
	}

	if suspect {
		// For example, 200 lost files can require a look even though the scan ran.
		return 3
	}

	return 0
}

// scanError prints an error and gives the exit code for it.
func scanError(w io.Writer, err error) int {
	fmt.Fprintf(w, "scan: %s\n", library.TerminalText(err.Error()))

	return 1
}
