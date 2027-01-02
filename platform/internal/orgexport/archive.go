package orgexport

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"hash"
	"io"
	"slices"
	"strings"
	"time"

	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// FormatVersion is the version of the file's form, which programs read.
// Taking a file or a field out, giving one another name or changing what
// it means raises it. A reader passes over the folders, files and fields
// that it does not know, so adding one does not.
const FormatVersion = 1

// What is kept in memory of every file until the last is written is its
// name, length and digest, so both are bounded. A page is two files, or
// three with comments.
const (
	maxFiles     = 100_000
	maxNameBytes = 32 << 20
	// maxEmails is over what a Part of email writes, which also has those
	// that came while it wrote.
	maxEmails = 1_100_000
)

const (
	manifestName = "manifest.json"
	readmeName   = "README.txt"
)

// The folders of the file, each a part of what a company has.
const (
	FolderDocuments    = "documents"
	FolderTrash        = "trash"
	FolderTasks        = "tasks"
	FolderOrganization = "organization"
	FolderRecords      = "records"
	FolderEmail        = "email"
)

// manifest is what the file says of itself to a program.
type manifest struct {
	Format       string    `json:"format"`
	Version      int       `json:"version"`
	Organization string    `json:"organization"`
	ReadFrom     time.Time `json:"readFrom"`
	ReadTo       time.Time `json:"readTo"`
	Parts        []string  `json:"parts"`
	// Files is written one at a time ([archive.manifest]).
	Files []manifestFile `json:"files"`
	// LeftOut counts what did not open, and LeftOutItems names the first
	// of it.
	LeftOut      int            `json:"leftOut"`
	LeftOutItems []manifestItem `json:"leftOutItems"`
	// EmailsLeftOut counts the oldest emails a file does not hold.
	EmailsLeftOut int `json:"emailsLeftOut,omitempty"`
}

type manifestFile struct {
	Name   string `json:"name"`
	Size   int64  `json:"size"`
	SHA256 string `json:"sha256"`
}

type manifestItem struct {
	Kind string `json:"kind"`
	ID   string `json:"id"`
}

// archive writes the ZIP as a stream.
type archive struct {
	zip   *zip.Writer
	began time.Time
	files []archived
	// nameBytes is how many bytes the names of all files have.
	nameBytes int
	// emails is how many emails there are, which the other files' bounds
	// do not count, and olderEmails how many are left out.
	emails, olderEmails int
	open                *archiving
}

type archived struct {
	name string
	size int64
	sum  [sha256.Size]byte
}

// archiving is the file being written.
type archiving struct {
	name string
	to   io.Writer
	size int64
	sum  hash.Hash
}

func newArchive(to io.Writer, began time.Time) *archive {
	return &archive{zip: zip.NewWriter(to), began: began.UTC().Truncate(time.Second)}
}

// Write implements io.Writer for the file being written.
func (f *archiving) Write(p []byte) (int, error) {
	n, err := f.to.Write(p)
	f.size += int64(n)
	_, _ = f.sum.Write(p[:n])
	return n, err
}

// add begins a file of a part, where there is room for one more.
func (a *archive) add(name string, packed bool) (io.Writer, error) {
	a.end()
	// Emails have a bound of their own, so that however many there are the
	// rest of what a company has is in its file.
	if strings.HasPrefix(name, FolderEmail+"/") && strings.HasSuffix(name, ".eml") {
		if a.emails++; a.emails > maxEmails {
			return nil, errTooLarge
		}
		return a.create(name, packed)
	}
	if a.nameBytes += len(name); len(a.files)-a.emails >= maxFiles || a.nameBytes > maxNameBytes {
		return nil, errTooLarge
	}
	return a.create(name, packed)
}

func (a *archive) create(name string, packed bool) (io.Writer, error) {
	a.end()
	method := zip.Deflate
	if packed {
		method = zip.Store
	}
	to, err := a.zip.CreateHeader(&zip.FileHeader{Name: name, Method: method, Modified: a.began})
	if err != nil {
		return nil, errorx.Wrap(err, "begin a file of an export")
	}
	a.open = &archiving{name: name, to: to, sum: sha256.New()}
	return a.open, nil
}

// end ends the file being written.
func (a *archive) end() {
	if a.open == nil {
		return
	}
	a.files = append(a.files, archived{name: a.open.name, size: a.open.size, sum: [sha256.Size]byte(a.open.sum.Sum(nil))})
	a.open = nil
}

// parts are the folders that hold a file, in the order they were begun.
func (a *archive) parts() []string {
	out := []string{}
	for _, f := range a.files {
		if folder, _, ok := strings.Cut(f.name, "/"); ok && !slices.Contains(out, folder) {
			out = append(out, folder)
		}
	}
	return out
}

// close writes what the file says of itself and ends it.
func (a *archive) close(org grn.GRN, until time.Time, passed int, named []Item) error {
	a.end()
	until = until.UTC().Truncate(time.Second)
	parts := a.parts()
	to, err := a.create(readmeName, false)
	if err != nil {
		return err
	}
	if _, err := io.WriteString(to, readme(parts, a.began, until, passed, a.olderEmails)); err != nil {
		return err
	}
	a.end()

	to, err = a.create(manifestName, false)
	if err != nil {
		return err
	}
	m := manifest{
		Format: "garam-company-data", Version: FormatVersion, Organization: org.String(),
		ReadFrom: a.began, ReadTo: until, Parts: parts,
		Files: []manifestFile{}, LeftOut: passed, LeftOutItems: make([]manifestItem, len(named)), EmailsLeftOut: a.olderEmails,
	}
	for i, item := range named {
		m.LeftOutItems[i] = manifestItem{Kind: item.Kind, ID: item.ID}
	}
	if err := a.manifest(to, m); err != nil {
		return err
	}
	return errorx.Wrap(a.zip.Close(), "end an export")
}

// manifest writes m with the files so far where its empty list is. No
// text of m reads as that list, as a quote in one is written \".
func (a *archive) manifest(to io.Writer, m manifest) error {
	whole, err := encode(m, "", "  ")
	if err != nil {
		return err
	}
	const none = `"files": []`
	before, after, _ := bytes.Cut(append(whole, '\n'), []byte(none))
	if _, err := to.Write(append(before, strings.TrimSuffix(none, "[]")...)); err != nil {
		return err
	}
	files := List{to: to, prefix: "  "}
	for _, f := range a.files {
		if err := files.Add(manifestFile{Name: f.name, Size: f.size, SHA256: hex.EncodeToString(f.sum[:])}); err != nil {
			return err
		}
	}
	if err := files.end(); err != nil {
		return err
	}
	_, err = to.Write(after)
	return err
}

// readmeOf says what each folder holds, in English and in Korean.
var readmeOf = []struct{ folder, english, korean string }{
	{FolderDocuments, "documents of the organization and of its teams and projects, in Markdown. Beside each are its values (.page.json) and its comments (.comments.json), and a folder of its name holds the documents and files under it",
		"조직, 팀, 프로젝트의 문서(Markdown). 문서마다 속성(.page.json)과 댓글(.comments.json)이 옆에 있고, 같은 이름의 폴더에 그 아래의 문서와 파일이 있습니다"},
	{FolderTrash, "documents in the trash, in the same form", "휴지통에 있는 문서, 같은 형식"},
	{FolderTasks, "tasks, with their comments, questions and answers", "할 일과 그 댓글, 질문, 답"},
	{FolderOrganization, "members, teams, projects, roles, permission rules with each of their versions, bots, skills and connections", "구성원, 팀, 프로젝트, 역할, 권한 규칙과 그 모든 판, 봇, 스킬, 연결"},
	{FolderRecords, "records of access, of changes and of what was refused, one JSON value a line", "접근과 변경과 거절된 것의 기록, 한 줄에 JSON 값 하나"},
	{FolderEmail, "the email of bots, an .eml each with its attachments, and what is known of each. Spam, and email kept back while its domain was not connected, is not in it",
		"봇의 메일. 하나마다 첨부를 담은 .eml 파일과 그에 대한 기록. 스팸과, 도메인이 연결되지 않은 동안 보류된 메일은 들어 있지 않습니다"},
}

// readme is the text for the person who opens the file.
func readme(parts []string, from, to time.Time, passed, olderEmails int) string {
	var english, korean strings.Builder
	for _, r := range readmeOf {
		if slices.Contains(parts, r.folder) {
			fmt.Fprintf(&english, "  %s/: %s\n", r.folder, r.english)
			fmt.Fprintf(&korean, "  %s/: %s\n", r.folder, r.korean)
		}
	}
	leftOut, leftOutKorean := "", ""
	if passed > 0 {
		items := "items"
		if passed == 1 {
			items = "item"
		}
		leftOut = fmt.Sprintf("%d %s could not be included, or not whole. See \"leftOutItems\" in %s, which names at most %d.\n\n", passed, items, manifestName, MaxPassed)
		leftOutKorean = fmt.Sprintf("%d개를 넣지 못했거나 일부만 넣었습니다. %s의 \"leftOutItems\"에 최대 %d개까지 적혀 있습니다.\n\n", passed, manifestName, MaxPassed)
	}
	if olderEmails > 0 {
		leftOut += fmt.Sprintf("This file holds the newest emails only: %d older ones are not in %s/ as files. Their records are.\n\n", olderEmails, FolderEmail)
		leftOutKorean += fmt.Sprintf("메일은 최근 것만 파일로 담았습니다. 더 오래된 %d통은 %s/에 파일이 없고 기록만 있습니다.\n\n", olderEmails, FolderEmail)
	}
	between := [2]string{from.Format(time.RFC3339), to.Format(time.RFC3339)}
	return fmt.Sprintf(`Company data

This file was read from garam between %[1]s and %[2]s, so it is not a picture of one moment.

In it:
%[3]s
%[4]sA permission rule is in Cedar. Its "defaultVersion" is the version in force while its "status" is "active", and the text of a deleted rule is gone. A version's "dividedActions" says how its text is read. iam:org.update, iam:org.invite and iam:policy.attach have since been divided into parts. Where it is true, naming one of the three covers its parts. Where it is false, the version was stored before the division and is matched against the action each operation asked then, unless its text names a part, when it is read as a version stored since. What was refused is kept for 90 days from the last time. Past 10,000 kept in one organization, only how many there were in a day is. A message that was refused does not say whom it was to.

Not included: chats and messages, personal documents, records of bots on members' computers, and bot keys and passwords.

Files that people uploaded are as they uploaded them, and may hold a program. Open one only where you trust who made it.

%[7]s lists every other file with its length and SHA-256. Its "version" changes when the form of this file does.

---

회사 자료

%[1]s부터 %[2]s까지 가람에서 읽은 것이므로 한 순간의 모습이 아닙니다.

들어 있는 것:
%[5]s
%[6]s권한 규칙은 Cedar로 적혀 있습니다. "status"가 "active"인 동안 "defaultVersion"의 판이 쓰이고, 지운 규칙의 글은 남아 있지 않습니다. 판의 "dividedActions"는 그 글을 어떻게 읽는지 알려 줍니다. iam:org.update, iam:org.invite, iam:policy.attach는 나중에 더 작은 동작들로 나뉘었습니다. true이면 이 셋 중 하나를 적은 것이 나뉜 동작 모두를 가리킵니다. false이면 나뉘기 전에 저장한 판이어서 각 작업이 그때 묻던 동작으로 맞춰 보며, 글에 나뉜 동작이 적혀 있으면 나뉜 뒤에 저장한 판처럼 읽습니다. 거절된 것은 마지막으로 거절된 때부터 90일 동안 남습니다. 한 조직에 10,000개가 넘게 남으면 그 뒤로는 하루에 몇 번이었는지만 남습니다. 거절된 메시지에는 누구에게 보내려 했는지가 없습니다.

채팅과 메시지, 개인 문서, 구성원의 컴퓨터에 있는 봇의 기록, 봇의 열쇠와 비밀번호는 들어가지 않습니다.

사람들이 올린 파일은 올린 그대로이고 프로그램이 들어 있을 수 있습니다. 만든 사람을 믿을 때만 여세요.

%[7]s에는 나머지 모든 파일의 길이와 SHA-256이 있습니다. 이 파일의 형식이 바뀌면 그 안의 "version"이 바뀝니다.
`, between[0], between[1], english.String(), leftOut, korean.String(), leftOutKorean, manifestName)
}
