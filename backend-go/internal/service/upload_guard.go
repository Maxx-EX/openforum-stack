package service

import (
	"bytes"
	"io"
	"net/http"
	"path/filepath"
	"strings"
)

// uploadGuard implements the three-step check every upload passes through:
//
//  1. size and declared MIME must be plausible for the requested kind;
//  2. the first 512 bytes are sniffed, and the sniffed type must agree with the
//     declaration — a .jpg that is actually a PHP/HTML/ELF payload is refused;
//  3. the stored extension is derived from the sniffed type only, never from the
//     client-supplied filename.
//
// Active content (svg, html, js, php, exe) is never accepted; images are served
// from a separate directory with `X-Content-Type-Options: nosniff`.
type sniffedUpload struct {
	reader io.Reader
	mime   string
	ext    string
	head   []byte
}

var sniffExt = map[string]string{
	"image/jpeg":       ".jpg",
	"image/png":        ".png",
	"image/gif":        ".gif",
	"image/webp":       ".webp",
	"application/pdf":  ".pdf",
	"application/zip":  ".zip",
	"text/plain":       ".txt",
	"text/csv":         ".csv",
	"application/json": ".json",
}

var imageAllow = map[string]bool{"image/jpeg": true, "image/png": true, "image/gif": true, "image/webp": true}

var docAllow = map[string]bool{
	"application/pdf": true, "application/zip": true, "text/plain": true,
	"text/csv": true, "application/json": true,
}

// dangerousMarkers catch active content that DetectContentType reports as text
// or octet-stream.
var dangerousMarkers = [][]byte{
	[]byte("<svg"), []byte("<?php"), []byte("<html"), []byte("<script"),
	[]byte("<!doctype"), []byte("#!"),
}

func sniffUpload(declared string, r io.Reader) (*sniffedUpload, error) {
	head := make([]byte, 512)
	n, err := io.ReadFull(r, head)
	if err != nil && err != io.ErrUnexpectedEOF && err != io.EOF {
		return nil, err
	}
	head = head[:n]
	trimmed := bytes.ToLower(bytes.TrimSpace(head))
	for _, marker := range dangerousMarkers {
		if bytes.Contains(trimmed, marker) {
			return nil, Invalid("active content is not allowed in uploads")
		}
	}
	// Executables never belong on a community server.
	if len(head) >= 4 && (bytes.Equal(head[:4], []byte{0x7F, 'E', 'L', 'F'}) ||
		bytes.Equal(head[:2], []byte{'M', 'Z'})) {
		return nil, Invalid("executable files are not allowed")
	}
	detected := strings.TrimSpace(strings.Split(http.DetectContentType(head), ";")[0])
	declared = strings.TrimSpace(strings.Split(declared, ";")[0])
	if detected == "application/octet-stream" && declared != "" && docAllow[declared] {
		// Some archives and CSV exports sniff as octet-stream; fall back to the
		// declaration only for the non-executable document set.
		detected = declared
	}
	if detected == "text/xml" || detected == "text/html" || detected == "application/xhtml+xml" {
		return nil, Invalid("markup documents are not accepted; upload a PDF instead")
	}
	ext, ok := sniffExt[detected]
	if !ok {
		return nil, Invalid("unsupported file content (%s)", detected)
	}
	if declared != "" && declared != detected {
		// Office files are zip containers and legitimally declare docx/xlsx.
		office := strings.Contains(declared, "officedocument") || strings.Contains(declared, "msword") ||
			strings.Contains(declared, "ms-excel") || strings.Contains(declared, "presentation")
		if !(office && detected == "application/zip") {
			return nil, Invalid("file content does not match the declared type")
		}
	}
	reader := io.MultiReader(bytes.NewReader(head), r)
	return &sniffedUpload{reader: reader, mime: detected, ext: ext, head: head}, nil
}

// kindMatches enforces the kind/type pairing.
func (u *sniffedUpload) kindMatches(kind string) bool {
	switch kind {
	case "image":
		return imageAllow[u.mime]
	case "file":
		return docAllow[u.mime]
	}
	return false
}

// cleanExt strips anything unusual from a client-supplied extension. Kept for
// callers that need to display the original name; storage never uses it.
func cleanExt(name string) string {
	ext := strings.ToLower(filepath.Ext(name))
	if len(ext) > 10 {
		return ""
	}
	for _, r := range ext {
		if !(r >= 'a' && r <= 'z') && !(r >= '0' && r <= '9') && r != '.' {
			return ""
		}
	}
	return ext
}
