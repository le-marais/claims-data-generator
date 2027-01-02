package main

import (
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/le-marais/claimsgen/internal/domain/triangle"
)

// The companies in these tests are made up: no CAS data is in the repository.
const header = "GRCODE,GRNAME,AccidentYear,DevelopmentYear,DevelopmentLag,IncurredLosses,CumPaidLoss,BulkLoss,EarnedPremDIR,EarnedPremCeded,EarnedPremNet,Single,PostedReserves2007\r\n"

// twoYears is a two-year file in the CAS layout. Company 1 has every cell of
// the square; company 2 lacks accident year 2001 at lag 2.
const twoYears = header +
	"1,One,2000,2000,1,60,20,10,100,10,90,1,0\r\n" +
	"1,One,2000,2001,2,55,45,2,100,10,90,1,0\r\n" +
	"1,One,2001,2001,1,70,25,12,120,12,108,1,0\r\n" +
	"1,One,2001,2002,2,66,50,3,120,12,108,1,0\r\n" +
	"2,Two,2000,2000,1,30,10,5,50,0,50,1,0\r\n" +
	"2,Two,2000,2001,2,28,22,1,50,0,50,1,0\r\n" +
	"2,Two,2001,2001,1,35,12,6,60,0,60,1,0\r\n"

func load(t *testing.T, data string) ([]company, error) {
	t.Helper()
	return parse(strings.NewReader(data))
}

func TestLoadBuildsTheValuationTriangleAndItsDevelopment(t *testing.T) {
	refs, err := load(t, twoYears)
	if err != nil {
		t.Fatal(err)
	}
	want := []company{{
		Name:    "1",
		Company: "One",
		Paid:    triangle.Triangle{StartYear: 2000, Cells: [][]float64{{20, 45}, {25}}},
		// Incurred is the file's incurred less its bulk and IBNR reserves.
		Incurred:          triangle.Triangle{StartYear: 2000, Cells: [][]float64{{50, 53}, {58}}},
		DevelopedIncurred: triangle.Triangle{StartYear: 2000, Cells: [][]float64{{50, 53}, {58, 63}}},
		DevelopedPaid:     triangle.Triangle{StartYear: 2000, Cells: [][]float64{{20, 45}, {25, 50}}},
		EarnedPremium:     []float64{90, 108},
		DirectPremium:     []float64{100, 120},
	}}
	if !reflect.DeepEqual(refs, want) {
		t.Fatalf("got %+v\nwant %+v (company 2 lacks a cell and is left out)", refs, want)
	}
}

func TestLoadRejectsBadFiles(t *testing.T) {
	for _, tc := range []struct {
		name, data, want string
	}{
		{"empty", "", "empty"},
		{"header only", header, "no rows"},
		{"missing column", "GRCODE,GRNAME,AccidentYear,DevelopmentLag,IncurredLosses,BulkLoss,CumPaidLoss,EarnedPremDIR\r\n1,One,2000,1,1,0,1,1\r\n", "EarnedPremNet"},
		{"bad number", header + "1,One,2000,2000,1,x,20,10,100,10,90,1,0\r\n", "line 2: IncurredLosses"},
		{"duplicate row", twoYears + "1,One,2000,2000,1,60,20,10,100,10,90,1,0\r\n", "duplicate"},
		{"no complete company", header + "2,Two,2000,2000,1,30,10,5,50,0,50,1,0\r\n2,Two,2001,2001,1,35,12,6,60,0,60,1,0\r\n", "no company"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := load(t, tc.data)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("got error %v, want one containing %q", err, tc.want)
			}
		})
	}
}

func TestLoadFileErrorsOnMissingFile(t *testing.T) {
	if _, err := loadFile(filepath.Join(t.TempDir(), "missing.csv")); err == nil {
		t.Fatal("loadFile on a missing file: want error, got nil")
	}
}
