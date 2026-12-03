package rag

import (
	"bytes"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
)

var textExt = map[string]bool{
	".md": true, ".markdown": true, ".txt": true, ".go": true,
	".py": true, ".json": true, ".yaml": true, ".yml": true,
	".sh": true, ".bash": true, ".csv": true, ".log": true,
	".html": true, ".htm": true, ".css": true, ".js": true,
	".ts": true, ".tsx": true, ".jsx": true, ".toml": true,
	".ini": true, ".cfg": true, ".mod": true, ".pdf": true,
}

var skipDirs = map[string]bool{
	".git": true, ".hg": true, ".svn": true,
	"node_modules": true, "vendor": true, "bin": true,
	"build": true, "dist": true, ".rag": true,
}

// Extract читает документ без структурного разбиения PDF.
func Extract(path string) ([]Page, error) {
	return ExtractWithStrategy(path, "fixed")
}

// ExtractWithStrategy читает документ. Для PDF стратегия structural режет
// страницу на смысловые секции по найденным заголовкам.
func ExtractWithStrategy(path, strategy string) ([]Page, error) {
	if strings.EqualFold(filepath.Ext(path), ".pdf") {
		return extractPDF(path, strategy == "structural")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("чтение %s: %w", path, err)
	}
	if bytes.IndexByte(data, 0) >= 0 {
		return nil, fmt.Errorf("%s: бинарный файл, не текст", path)
	}
	text := NormalizeText(string(data))
	if text == "" {
		return nil, fmt.Errorf("%s: пустой текст", path)
	}
	return []Page{{Number: 1, Text: text}}, nil
}

func extractPDF(path string, structural bool) ([]Page, error) {
	bin, err := exec.LookPath("pdftotext")
	if err != nil {
		return nil, fmt.Errorf("pdftotext не найден; установите poppler (brew install poppler)")
	}
	cmd := exec.Command(bin, "-layout", path, "-")
	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("pdftotext %s: %w", path, err)
	}
	var pages []Page
	for i, raw := range strings.Split(string(out), "\f") {
		text := NormalizeText(raw)
		if text == "" {
			continue
		}
		pages = append(pages, Page{Number: i + 1, Text: text})
	}
	if len(pages) == 0 {
		return nil, fmt.Errorf("%s: PDF не содержит текста (возможно, скан; нужен OCR)", path)
	}
	sections, headings, sectionErr := pdfSectionDetails(path)
	if sectionErr != nil {
		if fallback, err := pdfSections(path); err == nil {
			sections = fallback
		}
	}
	if sections != nil {
		last := ""
		for i := range pages {
			if section := sections[pages[i].Number]; section != "" {
				last = section
			}
			pages[i].Section = last
		}
	}
	if structural && len(headings) > 0 {
		var split []Page
		previous := ""
		for _, page := range pages {
			pageHeads := headings[page.Number]
			prefix := previous
			if prefix == "" {
				prefix = page.Section
			}
			split = append(split, splitPageByHeadings(page, pageHeads, prefix)...)
			end := page.Section
			for _, h := range pageHeads {
				if h.Path != "" {
					end = h.Path
				}
			}
			previous = end
		}
		pages = split
	}
	return pages, nil
}

// CollectFiles собирает текстовые файлы под roots, пропуская секреты,
// скрытые имена, symlink и слишком большие файлы.
func CollectFiles(roots []string) ([]string, error) {
	var files []string
	seen := map[string]bool{}
	for _, root := range roots {
		root = strings.TrimSpace(root)
		if root == "" {
			continue
		}
		abs, err := filepath.Abs(root)
		if err != nil {
			return nil, err
		}
		info, err := os.Stat(abs)
		if err != nil {
			return nil, fmt.Errorf("путь %s: %w", root, err)
		}
		if !info.IsDir() {
			if isTextPath(abs) && !isSecretName(filepath.Base(abs)) {
				files = append(files, abs)
			}
			continue
		}
		err = filepath.WalkDir(abs, func(path string, d fs.DirEntry, walkErr error) error {
			if walkErr != nil {
				return walkErr
			}
			name := d.Name()
			if d.IsDir() {
				if path != abs && (skipDirs[name] || strings.HasPrefix(name, ".")) {
					return fs.SkipDir
				}
				return nil
			}
			if d.Type()&os.ModeSymlink != 0 {
				return nil
			}
			if strings.HasPrefix(name, ".") || isSecretName(name) || !isTextPath(path) {
				return nil
			}
			info, err := d.Info()
			if err != nil {
				return err
			}
			if info.Size() > 20<<20 {
				return nil
			}
			files = append(files, path)
			return nil
		})
		if err != nil {
			return nil, err
		}
	}
	sort.Strings(files)
	out := files[:0]
	for _, file := range files {
		if !seen[file] {
			seen[file] = true
			out = append(out, file)
		}
	}
	return out, nil
}

func isTextPath(path string) bool {
	return textExt[strings.ToLower(filepath.Ext(path))]
}

func isSecretName(name string) bool {
	lower := strings.ToLower(name)
	if strings.HasPrefix(lower, ".env") || strings.HasPrefix(lower, "id_rsa") ||
		strings.Contains(lower, "credential") || strings.Contains(lower, "secret") {
		return true
	}
	switch strings.ToLower(filepath.Ext(name)) {
	case ".pem", ".key", ".p12", ".pfx":
		return true
	}
	return false
}
