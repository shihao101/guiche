package skillruntime

import (
 "archive/zip"
 "bytes"
 "fmt"
 "io"
 "math"
 "mime"
 "os"
 "path"
 "strings"
 "unicode/utf8"
)

type SkillArchiveResource struct { RelativePath string; MediaType string; ResourceType string; SizeBytes int64; ContentHash string; Content []byte }
type ParsedSkillArchive struct { Skill Skill; Document []byte; PackageHash string; Resources []SkillArchiveResource; ValidationReport map[string]any }

// ParseSkillArchive validates a package and keeps all imported files inert. Scripts are inventoried, never executed.
func ParseSkillArchive(raw []byte, limits RegistryLimits) (ParsedSkillArchive, error) {
 if limits.MaxSkillArchiveBytes > 0 && int64(len(raw)) > limits.MaxSkillArchiveBytes { return ParsedSkillArchive{}, fmt.Errorf("%w: archive byte budget exceeded", ErrSkillInvalid) }
 if len(raw) == 0 { return ParsedSkillArchive{}, fmt.Errorf("%w: empty ZIP", ErrSkillInvalid) }
 archive, err := zip.NewReader(bytes.NewReader(raw), int64(len(raw)))
 if err != nil { return ParsedSkillArchive{}, fmt.Errorf("%w: invalid ZIP: %v", ErrSkillInvalid, err) }
 seen := make(map[string]struct{}, len(archive.File))
 files := 0
 var unpacked int64
 var document []byte
 var documentPath string
 resources := make([]SkillArchiveResource, 0)
 for _, file := range archive.File {
  name, err := cleanSkillArchivePath(file.Name, limits.MaxSkillPathDepth)
  if err != nil { return ParsedSkillArchive{}, err }
  key := strings.ToLower(name)
  if _, exists := seen[key]; exists { return ParsedSkillArchive{}, fmt.Errorf("%w: duplicate path %q", ErrSkillInvalid, name) }
  seen[key] = struct{}{}
  if err := validateSkillArchiveEntry(file); err != nil { return ParsedSkillArchive{}, err }
  if file.FileInfo().IsDir() { continue }
  files++
  if limits.MaxSkillFiles > 0 && files > limits.MaxSkillFiles { return ParsedSkillArchive{}, fmt.Errorf("%w: file count budget exceeded", ErrSkillInvalid) }
  if file.UncompressedSize64 > uint64(math.MaxInt64) { return ParsedSkillArchive{}, fmt.Errorf("%w: ZIP entry size overflow", ErrSkillInvalid) }
  declared := int64(file.UncompressedSize64)
  if limits.MaxSkillUnpackedBytes > 0 && declared > limits.MaxSkillUnpackedBytes-unpacked { return ParsedSkillArchive{}, fmt.Errorf("%w: unpacked byte budget exceeded", ErrSkillInvalid) }
  if declared > math.MaxInt64-unpacked { return ParsedSkillArchive{}, fmt.Errorf("%w: unpacked ZIP size overflow", ErrSkillInvalid) }
  stream, err := file.Open()
  if err != nil { return ParsedSkillArchive{}, fmt.Errorf("%w: open entry: %v", ErrSkillInvalid, err) }
  var reader io.Reader = stream
  if declared < math.MaxInt64 { reader = io.LimitReader(stream, declared+1) }
  data, readErr := io.ReadAll(reader)
  closeErr := stream.Close()
  if readErr != nil { return ParsedSkillArchive{}, fmt.Errorf("%w: read entry: %v", ErrSkillInvalid, readErr) }
  if closeErr != nil { return ParsedSkillArchive{}, fmt.Errorf("%w: close entry: %v", ErrSkillInvalid, closeErr) }
  if int64(len(data)) != declared { return ParsedSkillArchive{}, fmt.Errorf("%w: ZIP entry size mismatch", ErrSkillInvalid) }
  unpacked += int64(len(data))
  if path.Base(name) == "SKILL.md" {
   if document != nil { return ParsedSkillArchive{}, fmt.Errorf("%w: more than one SKILL.md", ErrSkillInvalid) }
   document, documentPath = data, name
   continue
  }
  resources = append(resources, SkillArchiveResource{RelativePath:name, MediaType:skillResourceMediaType(name), ResourceType:skillResourceType(name), SizeBytes:int64(len(data)), ContentHash:contentHash(data), Content:data})
 }
 if document == nil { return ParsedSkillArchive{}, fmt.Errorf("%w: SKILL.md missing", ErrSkillInvalid) }
 skill, err := parseSkill("uploaded/"+documentPath, document, limits.MaxSkillFileBytes)
 if err != nil { return ParsedSkillArchive{}, fmt.Errorf("%w: %v", ErrSkillInvalid, err) }
 root := path.Dir(documentPath)
 if root != "." && path.Base(root) != skill.Name { return ParsedSkillArchive{}, fmt.Errorf("%w: ZIP root must match Skill name", ErrSkillInvalid) }
 for i := range resources {
  rel := resources[i].RelativePath
  if root != "." {
   prefix := root + "/"
   if !strings.HasPrefix(rel, prefix) { return ParsedSkillArchive{}, fmt.Errorf("%w: resource escapes package root", ErrSkillInvalid) }
   rel = strings.TrimPrefix(rel, prefix)
  }
  if rel == "" || rel == "SKILL.md" { return ParsedSkillArchive{}, fmt.Errorf("%w: invalid resource path", ErrSkillInvalid) }
  resources[i].RelativePath = rel
  resources[i].ResourceType = skillResourceType(rel)
  resources[i].MediaType = skillResourceMediaType(rel)
 }
 scripts := make([]map[string]any, 0)
 for _, item := range resources { if item.ResourceType == "SCRIPT" { scripts = append(scripts, map[string]any{"path":item.RelativePath,"size_bytes":item.SizeBytes,"content_hash":item.ContentHash,"language_hint":strings.TrimPrefix(path.Ext(item.RelativePath),"."),"execution":"NOT_EXECUTED"}) } }
 return ParsedSkillArchive{Skill:skill,Document:document,PackageHash:contentHash(raw),Resources:resources,ValidationReport:map[string]any{
  "status":"VALID","checks":[]string{"zip_structure","path_safety","symlink_rejection","duplicate_path_rejection","front_matter","domain","capability","utf8","resource_hashes"},
  "resource_count":len(resources),"script_count":len(scripts),"scripts":scripts,"scripts_executed":false,"content_requires_runtime_trust_review":true,
 }},nil
}

func cleanSkillArchivePath(value string, maxDepth int) (string,error) {
 if value=="" || !utf8.ValidString(value) || strings.ContainsRune(value,0) || strings.Contains(value,"\\") || strings.HasPrefix(value,"/") || (len(value)>1 && value[1]==':') { return "",fmt.Errorf("%w: malformed or platform-specific ZIP path",ErrSkillInvalid) }
 cleaned:=strings.TrimSuffix(value,"/")
 if cleaned=="" { return "",fmt.Errorf("%w: empty ZIP path",ErrSkillInvalid) }
 parts:=strings.Split(cleaned,"/")
 for _,part:=range parts { if part=="" || part=="." || part==".." { return "",fmt.Errorf("%w: ZIP path traversal",ErrSkillInvalid) } }
 if maxDepth>0 && len(parts)>maxDepth { return "",fmt.Errorf("%w: ZIP path depth budget exceeded",ErrSkillInvalid) }
 return path.Join(parts...),nil
}

func validateSkillArchiveEntry(file *zip.File) error {
 if file==nil || !utf8.ValidString(file.Name) || strings.ContainsRune(file.Name,0) || strings.Contains(file.Name,"\\") || file.Mode()&os.ModeSymlink!=0 { return fmt.Errorf("%w: unsupported ZIP entry",ErrSkillInvalid) }
 mode:=file.Mode()
 if !file.FileInfo().IsDir() && mode.Type()!=0 && !mode.IsRegular() { return fmt.Errorf("%w: non-regular ZIP entry",ErrSkillInvalid) }
 return nil
}

func skillResourceType(name string) string {
 switch { case strings.HasPrefix(name,"references/"):return "REFERENCE"; case strings.HasPrefix(name,"assets/"):return "ASSET"; case strings.HasPrefix(name,"scripts/"):return "SCRIPT"; default:return "OTHER" }
}
func skillResourceMediaType(name string) string { value:=mime.TypeByExtension(path.Ext(name));if value==""{return "application/octet-stream"};return value }
