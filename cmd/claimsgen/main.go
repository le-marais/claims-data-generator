// Command claimsgen generates fully synthetic insurance claims data -
// policies, claims and transactions, plus the monthly triangles and exposure
// aggregated from them - for use in reserving demos and tests.
package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"strings"

	"github.com/le-marais/claimsgen/internal/application"
	"github.com/le-marais/claimsgen/internal/domain/lob"
	"github.com/le-marais/claimsgen/internal/domain/shared"
	"github.com/le-marais/claimsgen/internal/domain/triangle"
	"github.com/le-marais/claimsgen/internal/infrastructure/config"
	csvout "github.com/le-marais/claimsgen/internal/infrastructure/csv"
	"github.com/le-marais/claimsgen/internal/infrastructure/random"
	"github.com/le-marais/claimsgen/internal/infrastructure/web"
)

const usage = `usage: claimsgen <command> [flags]

Commands:
  generate    generate policies.csv, claims.csv, transactions.csv,
              triangles.csv and exposure.csv
  ui          serve the browser UI on localhost, which also compares projected
              reserves with the actual outcome
  check       optionally compare a configuration's claims development with US
              industry data (Schedule P); writes no files

presets:
  motor-personal           illustrative US personal motor book (the default)
  motor-commercial         illustrative US commercial motor book of fleets
  motor-injury-surge       demo: personal motor with an unpriced injury surge;
                           needs a period of at least 24 months

Every claim runs to closure, so the output is fully developed unless you give
--valuation-date.

A run covers the months from --from to --to, both included. Yearly figures are
for calendar years, so a period starting or ending mid-year has a part year.

generate flags:
  --preset ID              embedded preset, from the list above
  --config PATH            line of business YAML, instead of a preset. Its
                           changes_over_time adds dated claims surges and
                           exposure ramps
  --seed N                 master random seed (default 1)
  --out DIR                output directory (default ./output)
  --from YYYY-MM           first month of the run (default 2017-01)
  --to YYYY-MM             last month of the run (default 2026-12)
  --initial-book-size N    policies written in the first calendar year, or
                           fleets on a fleet book (default 20000)
  --origin-basis B         monthly triangle origin: accident, underwriting or binder (default accident)
  --valuation-date D       write only what was known at a month end, such as
                           2026-09-30: open claims, outstanding case and a
                           triangle up to that month. Run again without it, on
                           the same seed, for the true outcome
  --section-detail         also write claim_sections.csv and
                           exposure_sections.csv, the section of cover of each
                           claim and the premium by origin month and section
  --episodes               also write claim_episodes.csv, each claim's open and
                           close dates per episode (a reopening is episode 2)

check flags:
  --reference ID           private_passenger_auto or commercial_auto (required)
  --sections A,B           sections of cover to compare, together (required);
                           both references are liability only, so leave out
                           physical damage
  --preset, --config, --seed, --from, --to, --initial-book-size
                           the run to check, as for generate; only whole
                           calendar years are compared

ui flags:
  --port N                 port to listen on (default 8080)
`

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

func run(args []string, stdout, stderr io.Writer) int {
	if len(args) < 1 {
		fmt.Fprint(stderr, usage)
		return 2
	}
	switch args[0] {
	case "generate":
		return runGenerate(args[1:], stdout, stderr)
	case "ui":
		return runUI(args[1:], stdout, stderr)
	case "check":
		return runCheck(args[1:], stdout, stderr)
	default:
		fmt.Fprint(stderr, usage)
		return 2
	}
}

// runFlags are the flags that say which run to generate.
type runFlags struct {
	preset, configPath string
	seed               uint64
	period             shared.Period
	initialBookSize    int
}

// monthValue is a flag holding a month, such as 2017-01.
type monthValue struct{ month *shared.Month }

func (v monthValue) String() string {
	if v.month == nil { // the zero value the flag package builds for usage
		return ""
	}
	return v.month.String()
}

func (v monthValue) Set(s string) error {
	m, err := shared.ParseMonth(s)
	if err != nil {
		return err
	}
	*v.month = m
	return nil
}

func addRunFlags(fs *flag.FlagSet) *runFlags {
	f := &runFlags{period: application.DefaultPeriod}
	fs.StringVar(&f.preset, "preset", "", "embedded preset: "+strings.Join(config.PresetIDs(), ", ")+" (default motor-personal)")
	fs.StringVar(&f.configPath, "config", "", "line of business YAML file, instead of a preset")
	fs.Uint64Var(&f.seed, "seed", 1, "master random seed")
	fs.Var(monthValue{&f.period.From}, "from", "first month of the run, as YYYY-MM")
	fs.Var(monthValue{&f.period.To}, "to", "last month of the run, as YYYY-MM")
	fs.IntVar(&f.initialBookSize, "initial-book-size", 20000, "policies in the first calendar year, or fleets on a fleet book")
	return f
}

// load resolves the line of business the flags name. It reports a failure to
// stderr and returns a nonzero exit code.
func (f *runFlags) load(stderr io.Writer) (lob.LineOfBusiness, int) {
	if f.preset != "" && f.configPath != "" {
		fmt.Fprintln(stderr, "claimsgen: --preset and --config cannot be combined")
		return lob.LineOfBusiness{}, 2
	}
	var (
		l   lob.LineOfBusiness
		err error
	)
	switch {
	case f.configPath != "":
		l, err = config.LoadFile(f.configPath)
	case f.preset != "":
		l, err = config.Preset(f.preset)
	default:
		l, err = config.MotorPersonal()
	}
	if err != nil {
		fmt.Fprintf(stderr, "claimsgen: config: %v\n", err)
		return lob.LineOfBusiness{}, 1
	}
	return l, 0
}

// generate loads the line of business and generates the run.
func (f *runFlags) generate(stderr io.Writer) (lob.LineOfBusiness, application.Dataset, int) {
	l, code := f.load(stderr)
	if code != 0 {
		return l, application.Dataset{}, code
	}
	ds, err := application.GenerateDataset(context.Background(), random.NewSource(f.seed), application.GenerateRequest{
		LOB:             l,
		Period:          f.period,
		InitialBookSize: f.initialBookSize,
	})
	if err != nil {
		fmt.Fprintf(stderr, "claimsgen: %v\n", err)
		return l, application.Dataset{}, 1
	}
	return l, ds, 0
}

func runGenerate(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("generate", flag.ContinueOnError)
	fs.SetOutput(stderr)
	rf := addRunFlags(fs)
	out := fs.String("out", "output", "output directory")
	originBasis := fs.String("origin-basis", "accident", "monthly triangle origin basis: accident, underwriting or binder")
	valuation := fs.String("valuation-date", "", "write only what was known at this month end, as YYYY-MM-DD")
	sectionDetail := fs.Bool("section-detail", false, "also write claim_sections.csv and exposure_sections.csv")
	episodes := fs.Bool("episodes", false, "also write claim_episodes.csv")
	if err := fs.Parse(args); err != nil {
		return 2
	}

	if err := rf.period.Validate(); err != nil {
		fmt.Fprintf(stderr, "claimsgen: %v\n", err)
		return 2
	}

	basis := triangle.OriginBasis(*originBasis)
	if err := basis.Validate(); err != nil {
		fmt.Fprintf(stderr, "claimsgen: %v\n", err)
		return 1
	}

	var valuationDate shared.Date
	if *valuation != "" {
		// Checked before spending time on the run.
		d, err := shared.ParseDate(*valuation)
		if err == nil {
			err = application.CheckValuationDate(d, rf.period)
		} else {
			err = fmt.Errorf("valuation date: %w", err)
		}
		if err != nil {
			fmt.Fprintf(stderr, "claimsgen: %v\n", err)
			return 2
		}
		valuationDate = d
	}

	l, ds, code := rf.generate(stderr)
	if code != 0 {
		return code
	}

	ag, err := application.Aggregate(ds, rf.period, basis)
	if err != nil {
		fmt.Fprintf(stderr, "claimsgen: %v\n", err)
		return 1
	}
	asAt := ""
	if valuationDate.IsZero() {
		if err = csvout.WriteDataset(*out, ds); err == nil {
			err = csvout.WriteAggregates(*out, ag)
		}
	} else {
		var ex application.Extract
		if ex, err = application.CutAt(ds, ag, valuationDate); err == nil {
			// The optional files below then describe the extract too.
			ds, ag = ex.Dataset, ex.Aggregates
			asAt = fmt.Sprintf(" as at %s, %d claims open", ex.Date, ex.Open())
			err = csvout.WriteExtract(*out, ex)
		}
	}
	if err != nil {
		fmt.Fprintf(stderr, "claimsgen: %v\n", err)
		return 1
	}

	if *sectionDetail {
		names := make([]string, len(l.Claims.Sections))
		for i, sec := range l.Claims.Sections {
			names[i] = sec.Name
		}
		if err := csvout.WriteSectionDetail(*out, names, ds, ag); err != nil {
			fmt.Fprintf(stderr, "claimsgen: %v\n", err)
			return 1
		}
	}

	if *episodes {
		if err := csvout.WriteEpisodes(*out, ds); err != nil {
			fmt.Fprintf(stderr, "claimsgen: %v\n", err)
			return 1
		}
	}

	fmt.Fprintf(stdout, "%s: wrote %d policies, %d claims, %d transactions, %d triangle rows, %d exposure rows to %s (seed %d)%s\n",
		l.Name, len(ds.Policies), len(ds.Claims), len(ds.Transactions),
		ag.Grid.Cells(), len(ag.Exposure), *out, rf.seed, asAt)
	return 0
}

// runCheck compares a run with a Schedule P reference on the sections the user
// names. A metric outside its band is a finding, not a failure, so it does
// not change the exit code.
func runCheck(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("check", flag.ContinueOnError)
	fs.SetOutput(stderr)
	rf := addRunFlags(fs)
	reference := fs.String("reference", "", "Schedule P line to compare with: private_passenger_auto or commercial_auto")
	sections := fs.String("sections", "", "comma-separated sections of cover to compare, together")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if err := rf.period.Validate(); err != nil {
		fmt.Fprintf(stderr, "claimsgen: %v\n", err)
		return 2
	}
	check := application.RealismCheck{Line: *reference}
	for name := range strings.SplitSeq(*sections, ",") {
		if name = strings.TrimSpace(name); name != "" {
			check.Sections = append(check.Sections, name)
		}
	}
	l, code := rf.load(stderr)
	if code != 0 {
		return code
	}
	// Check the choices before spending time on the run.
	if _, err := check.Reference(); err != nil {
		fmt.Fprintf(stderr, "claimsgen: %v\n", err)
		return 2
	}
	if _, err := check.SectionIndices(l); err != nil {
		fmt.Fprintf(stderr, "claimsgen: %v\n", err)
		return 2
	}
	if err := application.CheckRealismPeriod(rf.period); err != nil {
		fmt.Fprintf(stderr, "claimsgen: %v\n", err)
		return 2
	}
	l, ds, code := rf.generate(stderr)
	if code != 0 {
		return code
	}
	res, err := application.RunRealismCheck(ds, l, rf.period, check)
	if err != nil {
		fmt.Fprintf(stderr, "claimsgen: %v\n", err)
		return 1
	}
	outside, total := res.Report.Outside()
	fmt.Fprintf(stdout, "%s (seed %d) against Schedule P %s, %d companies\n", l.Name, rf.seed, res.Reference.Label, res.Reference.Companies)
	fmt.Fprintf(stdout, "sections compared: %s, %.0f%% of the run's gross paid\n", strings.Join(res.Sections, ", "), 100*res.PaidShare)
	if len(res.LeftOut) > 0 {
		fmt.Fprintf(stdout, "part years left out: %s\n", strings.Join(res.LeftOut, ", "))
	}
	fmt.Fprintf(stdout, "%d of %d metrics inside the companies' P5-P95 range\n\n", total-outside, total)
	fmt.Fprint(stdout, res.Report)
	return 0
}

func runUI(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("ui", flag.ContinueOnError)
	fs.SetOutput(stderr)
	port := fs.Int("port", 8080, "port to listen on")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	ln, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", *port))
	if err != nil {
		fmt.Fprintf(stderr, "claimsgen: cannot listen on port %d (%v); try --port\n", *port, err)
		return 1
	}
	fmt.Fprintf(stdout, "claimsgen ui: http://%s\n", ln.Addr())
	if err := http.Serve(ln, web.NewServer()); err != nil {
		fmt.Fprintf(stderr, "claimsgen: %v\n", err)
		return 1
	}
	return 0
}
