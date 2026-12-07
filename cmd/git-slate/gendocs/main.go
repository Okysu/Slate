package main

import (
	"fmt"
	"html/template"
	"os"
	"path/filepath"

	"github.com/git-slate/git-slate/cmd/git-slate/internal/commands"
	"github.com/git-slate/git-slate/core/i18n"
	"github.com/spf13/pflag"
)

type flagDoc struct {
	Name  string
	Usage string
}

type cmdDoc struct {
	Use   string
	Short string
	Flags []flagDoc
}

type pageDoc struct {
	Lang        string
	Title       string
	Subtitle    string
	GlobalFlags []flagDoc
	Commands    []cmdDoc
}

const htmlTmpl = `<!DOCTYPE html>
<html lang="{{.Lang}}">
<head>
<meta charset="utf-8">
<title>{{.Title}}</title>
<style>
  body { font-family: -apple-system, BlinkMacSystemFont, "Segoe UI", sans-serif; max-width: 900px; margin: 2rem auto; padding: 0 1rem; line-height: 1.6; color: #1f2937; }
  code { background: #f3f4f6; padding: 0.15rem 0.35rem; border-radius: 4px; }
  h1, h2, h3 { color: #111827; }
  table { border-collapse: collapse; width: 100%; margin: 0.75rem 0 1.5rem; }
  th, td { border: 1px solid #e5e7eb; padding: 0.5rem 0.75rem; text-align: left; }
  th { background: #f9fafb; }
</style>
</head>
<body>
<h1>{{.Title}}</h1>
<p>{{.Subtitle}}</p>
<h2>Global Flags</h2>
<table>
<thead><tr><th>Flag</th><th>Description</th></tr></thead>
<tbody>
{{range .GlobalFlags}}<tr><td><code>--{{.Name}}</code></td><td>{{.Usage}}</td></tr>
{{end}}
</tbody>
</table>
<h2>Commands</h2>
{{range .Commands}}
<h3><code>git slate {{.Use}}</code></h3>
<p>{{.Short}}</p>
{{if .Flags}}
<table>
<thead><tr><th>Flag</th><th>Description</th></tr></thead>
<tbody>
{{range .Flags}}<tr><td><code>--{{.Name}}</code></td><td>{{.Usage}}</td></tr>
{{end}}
</tbody>
</table>
{{end}}
{{end}}
</body>
</html>
`

func main() {
	outDir := filepath.Join("packaging", "man")
	if len(os.Args) > 1 {
		outDir = os.Args[1]
	}
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		fmt.Fprintf(os.Stderr, "mkdir %s: %v\n", outDir, err)
		os.Exit(1)
	}
	t := template.Must(template.New("help").Parse(htmlTmpl))

	for _, lang := range []string{i18n.LangZH, i18n.LangEN} {
		i18n.SetLanguage(lang)
		root := commands.NewRootCmd()
		doc := pageDoc{
			Lang:     lang,
			Title:    "git-slate",
			Subtitle: root.Short,
		}
		root.PersistentFlags().VisitAll(func(f *pflag.Flag) {
			doc.GlobalFlags = append(doc.GlobalFlags, flagDoc{Name: f.Name, Usage: f.Usage})
		})
		for _, sub := range root.Commands() {
			if sub.Hidden {
				continue
			}
			cd := cmdDoc{Use: sub.Use, Short: sub.Short}
			sub.LocalFlags().VisitAll(func(f *pflag.Flag) {
				cd.Flags = append(cd.Flags, flagDoc{Name: f.Name, Usage: f.Usage})
			})
			doc.Commands = append(doc.Commands, cd)
		}
		outPath := filepath.Join(outDir, fmt.Sprintf("git-slate.%s.html", lang))
		f, err := os.Create(outPath)
		if err != nil {
			fmt.Fprintf(os.Stderr, "create %s: %v\n", outPath, err)
			os.Exit(1)
		}
		if err := t.Execute(f, doc); err != nil {
			_ = f.Close()
			fmt.Fprintf(os.Stderr, "render %s: %v\n", outPath, err)
			os.Exit(1)
		}
		_ = f.Close()
		fmt.Printf("generated %s\n", outPath)
	}
}
