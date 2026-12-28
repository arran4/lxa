package render

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/user"
	"strconv"
	"strings"
	"syscall"
	"text/tabwriter"
	"time"

	"github.com/arran4/lxa/internal/scanner"
)

// Renderer handles formatting output.
type Renderer struct {
	out             io.Writer
	tw              *tabwriter.Writer
	opts            Options
	termWidth       int
	isTerminal      bool
	jsonOutputFound bool
	headerPrinted   bool
	columnsOutput   []string // buffer for multi-column output
}

// Options configure the renderer.
type Options struct {
	JSONOutput       bool
	Inspect          bool
	MaxTagsWidth     int
	MaxCommentWidth  int
	NoWrap           bool
	NoHeader         bool
	LongListing      bool
	NoGroup          bool
	NoUser           bool
	ShowHeader       bool // changed from ShowTitle
	ShowAuthor       bool
	ShowCreator      bool
	ShowOrigin       bool
	ShowChecksum     bool
	ShowSELinux      bool
	ShowSamba        bool
	ShowCapabilities bool
	ShowACL          bool
	XattrColumns     []string
	MaxXattrWidth    int
	SingleColumn     bool // -1 flag
	MultiColumn      bool // -C flag

	Escape           bool
	BlockSize        string
	Dired            bool
	Classify         string
	FileType         bool
	Format           string
	FullTime         bool
	GroupDirsFirst   bool
	HumanReadable    bool
	Si               bool
	Hyperlink        string
	IndicatorStyle   string
	Inode            bool
	Kibibytes        bool
	NumericUidGid    bool
	Literal          bool
	IndicatorSlash   bool
	HideControlChars bool
	ShowControlChars bool
	QuoteName        bool
	QuotingStyle     string
	AllocSize        bool
	TimeWord         string
	TimeStyle        string
	Tabsize          int
	WidthCols        int
	Context          bool
	Zero             bool
}

// New creates a new Renderer.
func New(out io.Writer, opts Options) *Renderer {
	r := &Renderer{
		out:  out,
		opts: opts,
	}

	if f, ok := out.(*os.File); ok {
		r.isTerminal = IsTerminal(f)
		r.termWidth = TerminalWidth(f)
	}

	if r.opts.JSONOutput {
		_, _ = fmt.Fprint(r.out, "[")
	} else if !r.opts.Inspect && !r.opts.MultiColumn && r.opts.Format != "commas" && r.opts.Format != "horizontal" {
		r.tw = tabwriter.NewWriter(r.out, 0, 0, 2, ' ', 0)
	}
	r.columnsOutput = []string{}

	return r
}

// File handles an incoming FileInfo.
func (r *Renderer) File(f scanner.FileInfo) {
	if r.opts.JSONOutput {
		if r.jsonOutputFound {
			_, _ = fmt.Fprint(r.out, ",\n")
		} else {
			_, _ = fmt.Fprint(r.out, "\n")
		}
		r.jsonOutputFound = true

		// Construct JSON representation
		v := map[string]interface{}{
			"path": f.Path,
		}
		if f.Error != nil {
			v["error"] = f.Error.Error()
		} else {
			v["type"] = f.Info.Mode().String()
			v["size"] = f.Info.Size()
			v["metadata"] = f.Metadata
		}

		b, _ := json.MarshalIndent(v, "  ", "  ")
		_, _ = fmt.Fprint(r.out, string(b))
		return
	}

	if r.opts.Inspect {
		r.renderInspect(f)
		return
	}

	if r.opts.ShowHeader && !r.opts.NoHeader && !r.headerPrinted && !r.opts.MultiColumn && r.opts.Format != "commas" && r.opts.Format != "horizontal" {
		header := []string{}
		if r.opts.Inode {
			header = append(header, "INODE")
		}
		if r.opts.AllocSize {
			header = append(header, "BLOCKS")
		}

		if r.opts.LongListing {
			if r.opts.Context {
				header = append(header, "SELINUX")
			}
			header = append(header, "PERMISSIONS", "NODE")
			if !r.opts.NoUser {
				header = append(header, "OWNER")
			}
			if !r.opts.NoGroup {
				header = append(header, "GROUP")
			}
			header = append(header, "SIZE", "MODIFIED")
		}

		header = append(header, "FILENAME")

		if r.opts.ShowAuthor {
			header = append(header, "AUTHOR")
		}
		if r.opts.ShowCreator {
			header = append(header, "CREATOR")
		}
		if r.opts.ShowOrigin {
			header = append(header, "ORIGIN")
		}
		if r.opts.ShowChecksum {
			header = append(header, "CHECKSUM")
		}

		if r.opts.ShowSELinux && !r.opts.Context {
			header = append(header, "SELINUX")
		}
		if r.opts.ShowSamba {
			header = append(header, "DOSATTRIB")
		}
		if r.opts.ShowCapabilities {
			header = append(header, "CAPABILITIES")
		}
		if r.opts.ShowACL {
			header = append(header, "ACL")
		}

		header = append(header, "TAGS", "COMMENTS")
		for _, name := range r.opts.XattrColumns {
			header = append(header, quoteXattrCell(name))
		}

		_, _ = fmt.Fprintln(r.tw, strings.Join(header, "\t"))
		r.headerPrinted = true
	}

	r.renderList(f)
}

// formatSize converts bytes to human readable format
func (r *Renderer) formatSize(b int64) string {
	// fallback for exact same output behavior as before when no flags are used.
	// `ls -l` original `lxa` formatted size human-readable by default.
	// Since we added flags, we should either keep lxa default or respect flags.
	// Let's keep lxa default which is human-readable unless a specific flag overrides it.
	// Actually, original lxa just called formatSize(b) which was ALWAYS human readable (powers of 1024).

	unit := int64(1024)
	if r.opts.Si {
		unit = 1000
	}

	if b < unit {
		return fmt.Sprintf("%d", b)
	}
	div, exp := unit, 0
	for n := b / unit; n >= unit; n /= unit {
		div *= unit
		exp++
	}
	return fmt.Sprintf("%.1f%c", float64(b)/float64(div), "KMGTPE"[exp])
}

// formatTime converts time to match standard ls -l like "Jan  1  2024" or "Jan  1 15:04"
func (r *Renderer) formatTime(t time.Time) string {
	if r.opts.FullTime || r.opts.TimeStyle == "full-iso" {
		return t.Format("2006-01-02 15:04:05.000000000 -0700")
	}
	if r.opts.TimeStyle == "long-iso" {
		return t.Format("2006-01-02 15:04")
	}
	if r.opts.TimeStyle == "iso" {
		now := time.Now()
		if t.Year() == now.Year() {
			return t.Format("01-02 15:04")
		}
		return t.Format("2006-01-02 ")
	}

	now := time.Now()
	year := t.Year()
	if year == now.Year() {
		return t.Format("Jan _2 15:04")
	}
	return t.Format("Jan _2  2006")
}

func (r *Renderer) renderList(f scanner.FileInfo) {
	if f.Error != nil {
		if r.tw != nil {
			_, _ = fmt.Fprintf(r.tw, "-\t-\t-\t-\t-\t-\t%s\t(error: %s)\t\n", f.Path, f.Error)
		} else {
			_, _ = fmt.Fprintf(r.out, "-\t-\t-\t-\t-\t-\t%s\t(error: %s)\t\n", f.Path, f.Error)
		}
		return
	}

	name := f.Path

	tagsStr := ""
	if f.Metadata.HasTags {
		tagsStr = strings.Join(f.Metadata.Tags, ",")
		tagsStr = r.truncate(tagsStr, r.opts.MaxTagsWidth)
	}

	cmntStr := ""
	if f.Metadata.HasCmnt {
		cmntStr = f.Metadata.Comment
		cmntStr = r.truncate(cmntStr, r.opts.MaxCommentWidth)
	}

	// File info extraction
	mode := f.Info.Mode().String()
	size := r.formatSize(f.Info.Size())
	modTime := r.formatTime(f.Info.ModTime())

	owner := "-"
	group := "-"
	node := "1"
	blocks := int64(0)
	inodeNum := uint64(0)

	if stat, ok := f.Info.Sys().(*syscall.Stat_t); ok {
		node = fmt.Sprint(stat.Nlink)
		blocks = stat.Blocks
		inodeNum = stat.Ino

		if u, err := user.LookupId(fmt.Sprint(stat.Uid)); err == nil {
			owner = u.Username
		} else {
			owner = fmt.Sprint(stat.Uid)
		}

		if g, err := user.LookupGroupId(fmt.Sprint(stat.Gid)); err == nil {
			group = g.Name
		} else {
			group = fmt.Sprint(stat.Gid)
		}

		if r.opts.NumericUidGid {
			owner = fmt.Sprint(stat.Uid)
			group = fmt.Sprint(stat.Gid)
		}
	}

	cols := []string{}
	if r.opts.Inode {
		cols = append(cols, fmt.Sprint(inodeNum))
	}
	if r.opts.AllocSize {
		allocStr := ""
		if r.opts.Kibibytes {
			allocStr = fmt.Sprint(blocks / 2)
		} else {
			allocStr = r.formatSize(blocks * 512)
		}
		cols = append(cols, allocStr)
	}

	if r.opts.LongListing {
		if r.opts.Context {
			cols = append(cols, r.truncate(f.Metadata.SELinux, 32))
		}

		cols = append(cols, mode, node)
		if !r.opts.NoUser {
			cols = append(cols, owner)
		}
		if !r.opts.NoGroup {
			cols = append(cols, group)
		}
		cols = append(cols, size, modTime)
	}

	formattedName := name

	// apply quotes
	if r.opts.QuoteName || r.opts.QuotingStyle == "c" {
		formattedName = fmt.Sprintf("%q", name)
	} else if r.opts.Escape {
		formattedName = fmt.Sprintf("%q", name)
		formattedName = formattedName[1 : len(formattedName)-1] // remove outer quotes
	}

	// append indicators
	if r.opts.IndicatorSlash || r.opts.IndicatorStyle == "slash" {
		if f.Info.IsDir() {
			formattedName += "/"
		}
	} else if r.opts.Classify == "always" || r.opts.IndicatorStyle == "classify" {
		if f.Info.IsDir() {
			formattedName += "/"
		} else if f.Info.Mode()&os.ModeSymlink != 0 {
			formattedName += "@"
		} else if f.Info.Mode()&0111 != 0 {
			formattedName += "*"
		} else if f.Info.Mode()&os.ModeNamedPipe != 0 {
			formattedName += "|"
		} else if f.Info.Mode()&os.ModeSocket != 0 {
			formattedName += "="
		}
	} else if r.opts.FileType || r.opts.IndicatorStyle == "file-type" {
		if f.Info.IsDir() {
			formattedName += "/"
		} else if f.Info.Mode()&os.ModeSymlink != 0 {
			formattedName += "@"
		} else if f.Info.Mode()&os.ModeNamedPipe != 0 {
			formattedName += "|"
		} else if f.Info.Mode()&os.ModeSocket != 0 {
			formattedName += "="
		}
	}

	if r.opts.Hyperlink == "always" {
		// simple terminal hyperlink escape
		formattedName = fmt.Sprintf("\033]8;;file://%s\033\\%s\033]8;;\033\\", f.Path, formattedName)
	}

	cols = append(cols, formattedName)

	if r.opts.ShowAuthor {
		author := ""
		if v, ok := f.Metadata.All["user.author"]; ok {
			author = string(v)
		}
		cols = append(cols, r.truncate(author, 20))
	}
	if r.opts.ShowCreator {
		creator := ""
		if v, ok := f.Metadata.All["user.creator"]; ok {
			creator = string(v)
		}
		cols = append(cols, r.truncate(creator, 20))
	}
	if r.opts.ShowOrigin {
		origin := ""
		if v, ok := f.Metadata.All["user.origin"]; ok {
			origin = string(v)
		}
		cols = append(cols, r.truncate(origin, 40))
	}
	if r.opts.ShowChecksum {
		checksum := ""
		if v, ok := f.Metadata.All["user.checksum"]; ok {
			checksum = string(v)
		}
		cols = append(cols, r.truncate(checksum, 32))
	}

	if r.opts.ShowSELinux && !r.opts.Context {
		cols = append(cols, r.truncate(f.Metadata.SELinux, 32))
	}

	if r.opts.ShowSamba {
		cols = append(cols, r.truncate(f.Metadata.DOSAttrib, 10))
	}

	if r.opts.ShowCapabilities {
		capStr := ""
		if len(f.Metadata.Capabilities) > 0 {
			capStr = "+"
		}
		cols = append(cols, capStr)
	}

	if r.opts.ShowACL {
		cols = append(cols, f.Metadata.ACL)
	}

	cols = append(cols, tagsStr, cmntStr)
	for _, name := range r.opts.XattrColumns {
		value, ok := f.Metadata.All[name]
		if !ok || value == nil {
			cols = append(cols, "-")
		} else {
			cell := quoteXattrCell(string(value))
			if max := r.opts.MaxXattrWidth; max > 0 {
				runes := []rune(cell)
				if len(runes) > max {
					cell = string(runes[:max-1]) + "…"
				}
			}
			cols = append(cols, cell)
		}
	}

	line := strings.Join(cols, "\t")
	if r.opts.Zero {
		line = strings.ReplaceAll(line, "\n", "") + string('\x00')
	}

	if r.opts.Format == "commas" || r.opts.Format == "horizontal" {
		r.columnsOutput = append(r.columnsOutput, line)
	} else if r.opts.MultiColumn {
		r.columnsOutput = append(r.columnsOutput, line)
	} else {
		if r.opts.Zero {
			_, _ = fmt.Fprint(r.tw, line)
		} else {
			_, _ = fmt.Fprintln(r.tw, line)
		}
	}
}

// quoteXattrCell keeps arbitrary attribute bytes on a single table cell.
// strconv.Quote preserves invalid UTF-8 and escapes terminal controls.
func quoteXattrCell(value string) string {
	quoted := strconv.Quote(value)
	if value == "" || value == "-" {
		return quoted
	}
	return quoted[1 : len(quoted)-1]
}

func (r *Renderer) renderInspect(f scanner.FileInfo) {
	_, _ = fmt.Fprintf(r.out, "Path: %s\n", f.Path)
	if f.Error != nil {
		_, _ = fmt.Fprintf(r.out, "  Error: %s\n\n", f.Error)
		return
	}

	_, _ = fmt.Fprintf(r.out, "  Type: %s\n", f.Info.Mode())
	_, _ = fmt.Fprintf(r.out, "  Size: %d\n", f.Info.Size())

	if !f.Metadata.HasXDG {
		_, _ = fmt.Fprintln(r.out, "  XDG Metadata: (none)")
	} else {
		_, _ = fmt.Fprintln(r.out, "  XDG Metadata:")
		if f.Metadata.HasTags {
			_, _ = fmt.Fprintf(r.out, "    tags: %s\n", strings.Join(f.Metadata.Tags, ", "))
		}
		if f.Metadata.HasCmnt {
			_, _ = fmt.Fprintf(r.out, "    comment: %s\n", f.Metadata.Comment)
		}
		if f.Metadata.HasRating {
			_, _ = fmt.Fprintf(r.out, "    rating: %s\n", f.Metadata.Rating)
		}
		for k, v := range f.Metadata.XDG {
			if k != "user.xdg.tags" && k != "user.xdg.comment" && k != "user.xdg.rating" {
				_, _ = fmt.Fprintf(r.out, "    %s: %s\n", strings.TrimPrefix(k, "user.xdg."), string(v))
			}
		}
	}

	if f.Metadata.SELinux != "" {
		_, _ = fmt.Fprintf(r.out, "  SELinux Context: %s\n", f.Metadata.SELinux)
	}

	if f.Metadata.DOSAttrib != "" {
		_, _ = fmt.Fprintf(r.out, "  Samba DOS Attributes: %s\n", f.Metadata.DOSAttrib)
	}

	if f.Metadata.ACL != "" {
		_, _ = fmt.Fprintf(r.out, "  ACL: %s\n", f.Metadata.ACL)
	}

	if len(f.Metadata.Capabilities) > 0 {
		_, _ = fmt.Fprintf(r.out, "  Capabilities: present\n")
	}

	var hasOther bool
	for k := range f.Metadata.All {
		if !strings.HasPrefix(k, "user.xdg.") {
			hasOther = true
			break
		}
	}

	if hasOther {
		_, _ = fmt.Fprintln(r.out, "  Other xattrs:")
		for k, v := range f.Metadata.All {
			if !strings.HasPrefix(k, "user.xdg.") {
				_, _ = fmt.Fprintf(r.out, "    %s: %s\n", k, string(v))
			}
		}
	}
	_, _ = fmt.Fprintln(r.out)
}

// Close finishes the output.
func (r *Renderer) Close() {
	if r.opts.JSONOutput {
		_, _ = fmt.Fprintln(r.out, "\n]")
	} else if r.opts.Format == "commas" {
		if len(r.columnsOutput) > 0 {
			out := strings.Join(r.columnsOutput, ", ")
			// basic wrap
			width := r.opts.WidthCols
			if width <= 0 {
				width = r.termWidth
			}
			if width <= 0 {
				width = 80
			}

			// simple word wrap
			lines := []string{}
			currLine := ""
			words := strings.Split(out, " ")
			for _, w := range words {
				if len(currLine)+len(w)+1 > width && currLine != "" {
					lines = append(lines, currLine)
					currLine = w
				} else {
					if currLine == "" {
						currLine = w
					} else {
						currLine += " " + w
					}
				}
			}
			if currLine != "" {
				lines = append(lines, currLine)
			}

			for _, l := range lines {
				_, _ = fmt.Fprintln(r.out, l)
			}
		}
	} else if r.opts.Format == "horizontal" || r.opts.MultiColumn {
		// Calculate columns layout
		if len(r.columnsOutput) == 0 {
			return
		}

		// For a simple column layout, we use a tabwriter but we write entries horizontally
		// To match `ls -C`, we format items side by side
		colTw := tabwriter.NewWriter(r.out, 0, 0, 4, ' ', 0)

		// Very basic horizontal wrapping based on terminal width (if available)
		// Assuming termWidth ~80 if not terminal
		width := r.opts.WidthCols
		if width <= 0 {
			width = r.termWidth
		}
		if width <= 0 {
			width = 80
		}

		var line []string
		var currWidth int

		for _, item := range r.columnsOutput {
			itemLen := len(item) + 4 // roughly adding tab width
			if currWidth+itemLen > width && len(line) > 0 {
				_, _ = fmt.Fprintln(colTw, strings.Join(line, "\t"))
				line = []string{item}
				currWidth = itemLen
			} else {
				line = append(line, item)
				currWidth += itemLen
			}
		}
		if len(line) > 0 {
			_, _ = fmt.Fprintln(colTw, strings.Join(line, "\t"))
		}
		colTw.Flush()
	} else if r.tw != nil {
		r.tw.Flush()
	}
}

func (r *Renderer) truncate(s string, max int) string {
	if !r.opts.NoWrap && r.isTerminal && r.termWidth > 0 {
		if r.termWidth < max {
			max = r.termWidth / 3
		}
	}
	if max <= 0 {
		return s
	}

	// simple utf8 aware truncate
	runes := []rune(s)
	if len(runes) > max {
		return string(runes[:max-1]) + "…" // U+2026 HORIZONTAL ELLIPSIS
	}
	return s
}
