package reporting

import (
	"errors"
	"testing"
)

func TestGenerateAcceptsOnlyMarkdownAndHTML(t *testing.T) {
	t.Parallel()
	service := &Service{}
	tests := []struct {
		name string
		formats []Format
		want error
	}{
		{name:"markdown", formats:[]Format{FormatMarkdown}},
		{name:"html", formats:[]Format{FormatHTML}},
		{name:"both", formats:[]Format{FormatMarkdown,FormatHTML}},
		{name:"pdf removed", formats:[]Format{Format("PDF")}, want:ErrUnsupportedFormat},
		{name:"docx removed", formats:[]Format{Format("DOCX")}, want:ErrUnsupportedFormat},
		{name:"three formats", formats:[]Format{FormatMarkdown,FormatHTML,Format("PDF")}, want:ErrInvalidInput},
	}
	for _,tt:=range tests {
		t.Run(tt.name,func(t *testing.T) {
			t.Parallel()
			_,err:=service.Generate(t.Context(),"project","report","user",GenerateInput{Formats:tt.formats,IdempotencyKey:"valid-idempotency-key"})
			if tt.want==nil {
				if !errors.Is(err,ErrInvalidInput) && !errors.Is(err,ErrUnsupportedFormat) {
					// Valid formats pass validation and reach the repository; nil repository is intentionally not used.
					if err==nil { t.Fatal("expected repository dependency error after format validation") }
				}
				if errors.Is(err,ErrInvalidInput)||errors.Is(err,ErrUnsupportedFormat) { t.Fatalf("valid formats rejected: %v",err) }
				return
			}
			if !errors.Is(err,tt.want) { t.Fatalf("Generate error=%v, want %v",err,tt.want) }
		})
	}
}
