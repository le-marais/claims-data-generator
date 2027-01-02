package csv

import (
	"fmt"
	"io"

	"github.com/le-marais/claimsgen/internal/application"
	"github.com/le-marais/claimsgen/internal/domain/shared"
)

// WriteExtract writes a run cut at a valuation date into dir, creating it if
// needed: the same five files as WriteDataset and WriteAggregates, holding
// only what was known at the date.
//
// claims.csv gains four columns: status (OPEN or CLOSED), and the claim's
// paid, recovered and outstanding amounts at the date. close_date is blank
// while the claim is open, and initial_estimate is blank on a claim reported
// but not yet opened. triangles.csv holds the observed cells only, so the
// cells after the valuation month are absent rather than zero.
func WriteExtract(dir string, ex application.Extract) error {
	open, err := dirOpener(dir)
	if err != nil {
		return err
	}
	return writeExtract(open, ex)
}

// WriteExtractZip writes WriteExtract's files into one zip archive on w.
func WriteExtractZip(w io.Writer, ex application.Extract) error {
	return writeZip(w, func(open opener) error { return writeExtract(open, ex) })
}

func writeExtract(open opener, ex application.Extract) error {
	if err := writePolicies(open, ex.Dataset); err != nil {
		return err
	}
	if err := writeFile(open, "claims.csv", claimsHeader+",status,paid,recovered,outstanding",
		len(ex.Dataset.Claims), func(i int) string {
			c := ex.Dataset.Claims[i]
			closeDate, estimate, status := "", "", "OPEN"
			if c.Opened() {
				estimate = c.InitialEstimate().String()
			}
			if c.Closed() {
				closeDate, status = c.CloseDate().String(), "CLOSED"
			}
			pos := ex.Positions[c.ID]
			return fmt.Sprintf("%d,%d,%s,%s,%s,%s,%s,%s,%s,%s",
				c.ID, c.PolicyID, c.OccurrenceDate, c.ReportDate(), closeDate, estimate,
				status, pos.Paid, pos.Recovered, pos.Outstanding)
		}); err != nil {
		return err
	}
	if err := writeTransactions(open, ex.Dataset); err != nil {
		return err
	}
	return writeAggregates(open, ex.Aggregates)
}

// dateOrBlank renders a date, or nothing for one not yet known.
func dateOrBlank(d shared.Date) string {
	if d.IsZero() {
		return ""
	}
	return d.String()
}
