package reporting

import (
	"errors"
	"testing"
)

func TestValidateReportFormatsAllowsOnlyMarkdownAndHTML(t *testing.T) {
	t.Parallel()
	tests:=[]struct{name string;formats []Format;want error}{
		{name:"markdown",formats:[]Format{FormatMarkdown}},
		{name:"html",formats:[]Format{FormatHTML}},
		{name:"both",formats:[]Format{FormatMarkdown,FormatHTML}},
		{name:"empty",formats:[]Format{},want:ErrInvalidInput},
		{name:"duplicate",formats:[]Format{FormatMarkdown,FormatMarkdown},want:ErrInvalidInput},
		{name:"too many",formats:[]Format{FormatMarkdown,FormatHTML,Format("PDF")},want:ErrInvalidInput},
		{name:"pdf removed",formats:[]Format{Format("PDF")},want:ErrUnsupportedFormat},
		{name:"docx removed",formats:[]Format{Format("DOCX")},want:ErrUnsupportedFormat},
	}
	for _,tt:=range tests {
		t.Run(tt.name,func(t *testing.T){
			t.Parallel()
			err:=validateReportFormats(tt.formats)
			if !errors.Is(err,tt.want) { t.Fatalf("validateReportFormats() error=%v, want %v",err,tt.want) }
		})
	}
}
