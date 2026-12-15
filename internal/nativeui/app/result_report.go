package app

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"networktoolkit/internal/resultexport"
)

// SaveResultReport encodes a frozen projected report off the UI thread, then
// uses the existing explicit Save dialog. It never exports an original job
// behind the caller's row and column selection.
func (s *Shell) SaveResultReport(report resultexport.Report, format string) {
	formats := map[string]string{"csv": "CSV spreadsheet", "docx": "Word document", "pdf": "PDF document", "html": "HTML report", "txt": "Text table"}
	name, ok := formats[format]
	if !ok {
		s.Toast("Choose a supported export format.", "error")
		return
	}
	Go(s, func() ([]byte, error) { return resultexport.Encode(report, format) }, func(data []byte, err error) {
		if err != nil {
			s.Toast("Could not create report: "+err.Error(), "error")
			return
		}
		filename := "Network_Toolkit_" + time.Now().Format("2006-01-02_150405") + "." + format
		s.SaveFile("Export results", filename, format, []FileFilter{{Label: name, Pattern: "*." + format}}, func(path string) {
			Go(s, func() (struct{}, error) {
				if strings.ToLower(filepath.Ext(path)) != "."+format {
					return struct{}{}, fmt.Errorf("choose a .%s filename for this format", format)
				}
				return struct{}{}, os.WriteFile(path, data, 0o644)
			}, func(_ struct{}, err error) {
				if err != nil {
					s.Toast("Could not save report: "+err.Error(), "error")
					return
				}
				s.Toast("Saved "+filepath.Base(path)+".", "success")
			})
		})
	})
}
