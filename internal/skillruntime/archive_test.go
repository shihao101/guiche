package skillruntime

import (
 "archive/zip"
 "bytes"
 "fmt"
 "os"
 "strings"
 "testing"
)

func TestParseSkillArchiveExtractsResourcesWithoutExecutingScripts(t *testing.T) {
 archive:=makeSkillArchive(t,map[string][]byte{
  "sample-skill/SKILL.md":[]byte("---\nname: sample-skill\ndescription: Sample reusable guidance.\ndomain: WEB\ncapability: web.passive_surface_review\nversion: 1.0.0\n---\nRead references only when needed.\n"),
  "sample-skill/references/auth.md":[]byte("Authentication reference."),
  "sample-skill/assets/template.json":[]byte("{\"example\":true}"),
  "sample-skill/scripts/check.py":[]byte("raise SystemExit('must never execute during import')"),
 })
 parsed,err:=ParseSkillArchive(archive,RegistryLimits{})
 if err!=nil{t.Fatalf("ParseSkillArchive: %v",err)}
 if parsed.Skill.Name!="sample-skill"||parsed.PackageHash==""||len(parsed.Resources)!=3{t.Fatalf("unexpected parsed package: %+v",parsed)}
 kinds:=map[string]bool{}
 for _,item:=range parsed.Resources{kinds[item.ResourceType]=true;if item.ContentHash!=contentHash(item.Content)||item.SizeBytes!=int64(len(item.Content)){t.Fatalf("resource metadata mismatch: %+v",item)}}
 if !kinds["REFERENCE"]||!kinds["ASSET"]||!kinds["SCRIPT"]{t.Fatalf("resource types missing: %v",kinds)}
 if parsed.ValidationReport["scripts_executed"]!=false{t.Fatal("scripts must never execute during import")}
 if !strings.Contains(fmt.Sprint(parsed.ValidationReport["checks"]),"path_safety"){t.Fatal("path safety check missing")}
}

func TestParseSkillArchiveRejectsUnsafePathsAndLinks(t *testing.T){
 doc:=[]byte("---\nname: sample-skill\ndescription: Sample.\ndomain: WEB\ncapability: web.passive_surface_review\nversion: 1.0.0\n---\n")
 cases:=[]struct{name string;entries map[string][]byte}{
  {"traversal",map[string][]byte{"sample-skill/SKILL.md":doc,"../outside.txt":[]byte("x")}},
  {"absolute",map[string][]byte{"sample-skill/SKILL.md":doc,"/outside.txt":[]byte("x")}},
  {"windows separator",map[string][]byte{"sample-skill/SKILL.md":doc,"sample-skill\\outside.txt":[]byte("x")}},
  {"outside root",map[string][]byte{"sample-skill/SKILL.md":doc,"other/ref.md":[]byte("x")}},
 }
 for _,tc:=range cases{t.Run(tc.name,func(t *testing.T){if _,err:=ParseSkillArchive(makeSkillArchive(t,tc.entries),RegistryLimits{});err==nil{t.Fatal("unsafe archive accepted")}})}
 var buffer bytes.Buffer
 writer:=zip.NewWriter(&buffer)
 header:=&zip.FileHeader{Name:"sample-skill/SKILL.md"}
 header.SetMode(os.ModeSymlink|0o777)
 entry,err:=writer.CreateHeader(header);if err!=nil{t.Fatal(err)}
 _,_=entry.Write(doc);if err:=writer.Close();err!=nil{t.Fatal(err)}
 if _,err:=ParseSkillArchive(buffer.Bytes(),RegistryLimits{});err==nil{t.Fatal("symlink entry accepted")}
}

func TestParseSkillArchiveUsesOperatorBudgetsAndZeroMeansUnlimited(t *testing.T){
 entries:=map[string][]byte{"sample-skill/SKILL.md":[]byte("---\nname: sample-skill\ndescription: Sample.\ndomain: WEB\ncapability: web.passive_surface_review\nversion: 1.0.0\n---\n\nUse the references only when they help answer the authorized task. Preserve observations and their sources.\n")}
 for i:=0;i<12;i++{entries[fmt.Sprintf("sample-skill/references/ref-%02d.md",i)]=[]byte("ref")}
 archive:=makeSkillArchive(t,entries)
 if _,err:=ParseSkillArchive(archive,RegistryLimits{});err!=nil{t.Fatalf("zero budgets invented limits: %v",err)}
 for _,limits:=range []RegistryLimits{{MaxSkillArchiveBytes:int64(len(archive)-1)},{MaxSkillUnpackedBytes:16},{MaxSkillFiles:2},{MaxSkillPathDepth:1}}{
  if _,err:=ParseSkillArchive(archive,limits);err==nil{t.Fatalf("configured ZIP budget ignored: %+v",limits)}
 }
}

func TestParseSkillArchiveRejectsDuplicateEntriesAndMissingDocument(t *testing.T){
 var buffer bytes.Buffer;writer:=zip.NewWriter(&buffer)
 doc:=[]byte("---\nname: sample-skill\ndescription: Sample.\ndomain: WEB\ncapability: web.passive_surface_review\nversion: 1.0.0\n---\n")
 for _,name:=range []string{"sample-skill/SKILL.md","sample-skill/SKILL.md"}{entry,err:=writer.Create(name);if err!=nil{t.Fatal(err)};_,_=entry.Write(doc)}
 if err:=writer.Close();err!=nil{t.Fatal(err)}
 if _,err:=ParseSkillArchive(buffer.Bytes(),RegistryLimits{});err==nil{t.Fatal("duplicate entries accepted")}
 missing:=makeSkillArchive(t,map[string][]byte{"sample-skill/references/readme.md":[]byte("no document")})
 if _,err:=ParseSkillArchive(missing,RegistryLimits{});err==nil{t.Fatal("missing SKILL.md accepted")}
}

func makeSkillArchive(t *testing.T,entries map[string][]byte)[]byte{
 t.Helper();var buffer bytes.Buffer;writer:=zip.NewWriter(&buffer)
 for name,data:=range entries{entry,err:=writer.Create(name);if err!=nil{t.Fatalf("create %q: %v",name,err)};if _,err:=entry.Write(data);err!=nil{t.Fatalf("write %q: %v",name,err)}}
 if err:=writer.Close();err!=nil{t.Fatalf("close ZIP: %v",err)};return buffer.Bytes()
}
