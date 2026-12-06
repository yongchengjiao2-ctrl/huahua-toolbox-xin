package studio

import (
	"bytes"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
	"unicode/utf16"
)

// ============================================================================
// Wave 2: Memo Recycle Bin (Soft Delete / Restore / Empty) & TXT/DOCX/PDF Export
// ============================================================================

// SoftDeleteMemo moves a memo into the recycle bin without permanently destroying attachments.
func (s *Service) SoftDeleteMemo(actor Actor, memoID string) (*MemoItem, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	m, ok := s.data.Memos[strings.TrimSpace(memoID)]
	if !ok || m == nil {
		return nil, ErrStudioNotFound
	}
	if !canWriteMemo(s.mode, actor, m) {
		return nil, ErrStudioForbidden
	}
	now := time.Now()
	m.DeletedAt = &now
	m.Shared = false
	m.SharedAt = nil
	m.Rev++
	m.UpdatedAt = now
	_ = s.saveLocked()
	return cloneJSON(m), nil
}

// ListTrashMemos returns soft-deleted memos owned by actor.
func (s *Service) ListTrashMemos(actor Actor) []*MemoItem {
	s.mu.RLock()
	defer s.mu.RUnlock()
	var out []*MemoItem
	for _, m := range s.data.Memos {
		if m == nil || m.DeletedAt == nil {
			continue
		}
		if !canWriteMemo(s.mode, actor, m) {
			continue
		}
		out = append(out, cloneJSON(m))
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].DeletedAt.After(*out[j].DeletedAt)
	})
	return out
}

// RestoreMemo recovers a soft-deleted memo from the recycle bin.
func (s *Service) RestoreMemo(actor Actor, memoID string) (*MemoItem, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	m, ok := s.data.Memos[strings.TrimSpace(memoID)]
	if !ok || m == nil {
		return nil, ErrStudioNotFound
	}
	if !canWriteMemo(s.mode, actor, m) {
		return nil, ErrStudioForbidden
	}
	m.DeletedAt = nil
	m.Rev++
	m.UpdatedAt = time.Now()
	_ = s.saveLocked()
	return cloneJSON(m), nil
}

// EmptyMemoTrash permanently removes all soft-deleted memos (and their attachment files) belonging to actor.
func (s *Service) EmptyMemoTrash(actor Actor) (int, error) {
	if s.mode == "server" && strings.TrimSpace(actor.UserID) == "" {
		return 0, ErrStudioForbidden
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	purged := 0
	for id, m := range s.data.Memos {
		if m == nil || m.DeletedAt == nil {
			continue
		}
		if !canWriteMemo(s.mode, actor, m) {
			continue
		}
		for _, att := range m.Attachments {
			delete(s.data.MemoMedia, att.FileID)
			_ = os.Remove(filepath.Join(s.mediaDir, att.FileID))
		}
		delete(s.data.Memos, id)
		purged++
	}
	if purged > 0 {
		if err := s.saveLocked(); err != nil {
			return purged, err
		}
	}
	return purged, nil
}

// ExportMemo exports a memo to .txt (UTF-8 BOM), real OOXML .docx, or standard valid .pdf (PDF 1.4 with CJK support).
func (s *Service) ExportMemo(actor Actor, memoID, format string) (data []byte, fileName, contentType string, err error) {
	m, err := s.GetMemo(actor, memoID)
	if err != nil {
		return nil, "", "", err
	}
	safeBase := strings.NewReplacer("/", "_", `\`, "_", ":", "_", "*", "_", "?", "_", `"`, "", "<", "", ">", "", "|", "").
		Replace(defaultStr(m.Title, "备忘录"))
	if len([]rune(safeBase)) > 80 {
		safeBase = string([]rune(safeBase)[:80])
	}
	if strings.TrimSpace(safeBase) == "" {
		safeBase = "备忘录"
	}

	plainBody := strings.ReplaceAll(m.Content, "\r\n", "\n")
	lines := strings.Split(plainBody, "\n")
	metaLine := fmt.Sprintf("作者：%s  |  更新：%s", m.OwnerName, m.UpdatedAt.Format("2006-01-02 15:04"))
	if len(m.Tags) > 0 {
		metaLine += "  |  标签：" + strings.Join(m.Tags, ", ")
	}

	switch strings.ToLower(strings.TrimSpace(format)) {
	case "txt":
		var buf bytes.Buffer
		buf.Write([]byte{0xEF, 0xBB, 0xBF}) // UTF-8 BOM for Windows Notepad
		buf.WriteString(m.Title + "\r\n")
		buf.WriteString(metaLine + "\r\n")
		buf.WriteString(strings.Repeat("-", 48) + "\r\n\r\n")
		buf.WriteString(strings.ReplaceAll(plainBody, "\n", "\r\n"))
		if len(m.Attachments) > 0 {
			buf.WriteString("\r\n\r\n[附件列表]\r\n")
			for _, att := range m.Attachments {
				buf.WriteString(fmt.Sprintf("- %s (%d bytes)\r\n", att.OriginalName, att.SizeBytes))
			}
		}
		return buf.Bytes(), safeBase + ".txt", "text/plain; charset=utf-8", nil

	case "docx", "doc":
		paras := []string{metaLine, ""}
		paras = append(paras, lines...)
		if len(m.Attachments) > 0 {
			paras = append(paras, "", "附件列表：")
			for _, att := range m.Attachments {
				paras = append(paras, fmt.Sprintf("- %s (%d bytes)", att.OriginalName, att.SizeBytes))
			}
		}
		raw, dErr := buildSimpleDocxBytes(m.Title, paras)
		if dErr != nil {
			return nil, "", "", dErr
		}
		return raw, safeBase + ".docx", "application/vnd.openxmlformats-officedocument.wordprocessingml.document", nil

	case "pdf":
		allLines := []string{m.Title, metaLine, ""}
		allLines = append(allLines, lines...)
		if len(m.Attachments) > 0 {
			allLines = append(allLines, "", "附件列表：")
			for _, att := range m.Attachments {
				allLines = append(allLines, fmt.Sprintf("- %s (%d bytes)", att.OriginalName, att.SizeBytes))
			}
		}
		pdfBytes := buildUnicodePDF14(allLines)
		return pdfBytes, safeBase + ".pdf", "application/pdf", nil

	default:
		return nil, "", "", fmt.Errorf("%w: 不支持的导出格式 %q（支持 txt / docx / pdf）", ErrStudioBadInput, format)
	}
}

// utf16BEHex encodes a UTF-8 string into PDF hex string bytes for UniGB-UTF16-H CMap CIDFont.
func utf16BEHex(s string) string {
	u16 := utf16.Encode([]rune(s))
	raw := make([]byte, len(u16)*2)
	for i, code := range u16 {
		raw[i*2] = byte(code >> 8)
		raw[i*2+1] = byte(code & 0xff)
	}
	return strings.ToUpper(hex.EncodeToString(raw))
}

func wrapMemoPDFLine(line string, maxUnits int) []string {
	if line == "" {
		return []string{""}
	}
	var out []string
	var cur strings.Builder
	units := 0
	for _, r := range line {
		w := 1
		if r > 127 {
			w = 2
		}
		if units+w > maxUnits && cur.Len() > 0 {
			out = append(out, cur.String())
			cur.Reset()
			units = 0
		}
		cur.WriteRune(r)
		units += w
	}
	if cur.Len() > 0 {
		out = append(out, cur.String())
	}
	return out
}

// buildUnicodePDF14 produces a valid multi-page PDF 1.4 binary document using standard Adobe CJK Type0
// font (STSong-Light / UniGB-UTF16-H) so Chinese and ASCII text render cleanly in Edge, Chrome, and Acrobat.
func buildUnicodePDF14(rawLines []string) []byte {
	var wrapped []string
	for _, ln := range rawLines {
		wrapped = append(wrapped, wrapMemoPDFLine(ln, 76)...)
	}
	if len(wrapped) == 0 {
		wrapped = []string{" "}
	}

	const linesPerPage = 44
	var pageStreams []string
	for i := 0; i < len(wrapped); i += linesPerPage {
		end := i + linesPerPage
		if end > len(wrapped) {
			end = len(wrapped)
		}
		var st strings.Builder
		st.WriteString("BT\n")
		y := 780
		for j, line := range wrapped[i:end] {
			fontSize := 11
			if i == 0 && j == 0 {
				fontSize = 16
			}
			st.WriteString(fmt.Sprintf("/F1 %d Tf\n", fontSize))
			st.WriteString(fmt.Sprintf("1 0 0 1 54 %d Tm\n", y))
			if strings.TrimSpace(line) != "" {
				st.WriteString("<" + utf16BEHex(line) + "> Tj\n")
			}
			if i == 0 && j == 0 {
				y -= 24
			} else {
				y -= 16
			}
		}
		st.WriteString("ET\n")
		pageStreams = append(pageStreams, st.String())
	}

	// PDF objects:
	// 1: Catalog, 2: Pages, 3: Type0 CJK Font, 4: CIDFontType0, 5: FontDescriptor
	// 6..: Page + Content pairs
	var objects []string
	pageObjIDs := make([]int, 0, len(pageStreams))
	firstPageID := 6
	for idx := range pageStreams {
		pageObjIDs = append(pageObjIDs, firstPageID+idx*2)
	}
	var kidsRefs []string
	for _, id := range pageObjIDs {
		kidsRefs = append(kidsRefs, fmt.Sprintf("%d 0 R", id))
	}

	objects = append(objects,
		`<< /Type /Catalog /Pages 2 0 R >>`,
		fmt.Sprintf(`<< /Type /Pages /Kids [ %s ] /Count %d >>`, strings.Join(kidsRefs, " "), len(pageObjIDs)),
		`<< /Type /Font /Subtype /Type0 /BaseFont /STSong-Light /Encoding /UniGB-UTF16-H /DescendantFonts [ 4 0 R ] >>`,
		`<< /Type /Font /Subtype /CIDFontType0 /BaseFont /STSong-Light /CIDSystemInfo << /Registry (Adobe) /Ordering (GB1) /Supplement 4 >> /FontDescriptor 5 0 R /DW 1000 >>`,
		`<< /Type /FontDescriptor /FontName /STSong-Light /Flags 4 /FontBBox [ -250 -250 1000 900 ] /ItalicAngle 0 /Ascent 880 /Descent -120 /CapHeight 700 /StemV 80 >>`,
	)

	for idx, stream := range pageStreams {
		contentID := firstPageID + idx*2 + 1
		objects = append(objects,
			fmt.Sprintf(`<< /Type /Page /Parent 2 0 R /MediaBox [ 0 0 595 842 ] /Resources << /Font << /F1 3 0 R >> >> /Contents %d 0 R >>`, contentID),
			fmt.Sprintf("<< /Length %d >>\nstream\n%sendstream", len(stream), stream),
		)
	}

	var out bytes.Buffer
	out.WriteString("%PDF-1.4\n%\xE2\xE3\xCF\xD3\n")
	offsets := make([]int, len(objects)+1)
	for i, obj := range objects {
		objNum := i + 1
		offsets[objNum] = out.Len()
		out.WriteString(fmt.Sprintf("%d 0 obj\n%s\nendobj\n", objNum, obj))
	}
	xrefOffset := out.Len()
	out.WriteString(fmt.Sprintf("xref\n0 %d\n", len(objects)+1))
	out.WriteString("0000000000 65535 f \n")
	for i := 1; i <= len(objects); i++ {
		out.WriteString(fmt.Sprintf("%010d 00000 n \n", offsets[i]))
	}
	out.WriteString(fmt.Sprintf("trailer\n<< /Size %d /Root 1 0 R >>\nstartxref\n%d\n%%%%EOF\n", len(objects)+1, xrefOffset))
	return out.Bytes()
}
