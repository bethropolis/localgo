package send

import (
	"os"
	"path/filepath"
	"strings"
)

// matchesExclude reports whether a path matches any exclude glob. Patterns are
// tested against the base name and the slash-normalized relative path.
func matchesExclude(path, rel string, patterns []string) bool {
	if len(patterns) == 0 {
		return false
	}
	base := filepath.Base(path)
	rel = filepath.ToSlash(rel)
	for _, pattern := range patterns {
		pattern = strings.TrimSpace(pattern)
		if pattern == "" {
			continue
		}
		if ok, _ := filepath.Match(pattern, base); ok {
			return true
		}
		if ok, _ := filepath.Match(pattern, rel); ok {
			return true
		}
		if ok, _ := filepath.Match(pattern, filepath.Base(rel)); ok {
			return true
		}
	}
	return false
}

func getFilesWithRelativePaths(paths []string, exclude []string) (map[string]string, error) {
	result := make(map[string]string)
	for _, p := range paths {
		p = filepath.Clean(p)
		info, err := os.Stat(p)
		if err != nil {
			return nil, err
		}
		if info.IsDir() {
			baseDir := filepath.Dir(p)
			err = filepath.Walk(p, func(path string, fInfo os.FileInfo, err error) error {
				if err != nil {
					return err
				}
				rel, relErr := filepath.Rel(baseDir, path)
				if relErr != nil {
					rel = filepath.Base(path)
				}
				if fInfo.IsDir() {
					// Never prune the directory the user explicitly asked for.
					if path != p && matchesExclude(path, rel, exclude) {
						return filepath.SkipDir
					}
					return nil
				}
				if matchesExclude(path, rel, exclude) {
					return nil
				}
				result[path] = filepath.ToSlash(rel)
				return nil
			})
			if err != nil {
				return nil, err
			}
		} else {
			if matchesExclude(p, filepath.Base(p), exclude) {
				continue
			}
			result[p] = filepath.Base(p)
		}
	}
	return result, nil
}
