package context

import (
	"golang.org/x/text/unicode/norm"
	"math"
	"regexp"
	"sort"
	"strings"
)

var stopwords = func() map[string]bool {
	m := map[string]bool{}
	for _, s := range strings.Fields(`de la que el en y a los del se las por un para con no una su al lo como mas pero sus le ya o u este si porque esta entre cuando muy sin sobre tambien me hasta hay donde quien desde todo nos durante todos uno les ni contra otros ese eso ante ellos e esto mi antes algunos unos yo otro otras otra tanto esa estos mucho quienes nada muchos cual cuales poco ella estar estas algunas algo nosotros mis tu te ti tus ellas os esos esas es son ser fue era sera favor hola gracias dame dime podes puedes quiero queres quieres the an and or of to in on for with is are was were be by at as it this that from i you my we our your what how can do does`) {
		m[s] = true
	}
	return m
}()

func Tokenize(s string) []string {
	s = norm.NFD.String(strings.ToLower(s))
	s = strings.Map(func(r rune) rune {
		if r >= 0x0300 && r <= 0x036f {
			return -1
		}
		return r
	}, s)
	parts := strings.FieldsFunc(s, func(r rune) bool { return !(r >= 'a' && r <= 'z' || r >= '0' && r <= '9') })
	out := []string{}
	for _, t := range parts {
		if len(t) < 2 || stopwords[t] {
			continue
		}
		if len(t) > 3 && !strings.ContainsAny(t, "0123456789") {
			if strings.HasSuffix(t, "ciones") || strings.HasSuffix(t, "iones") {
				t = t[:len(t)-2]
			} else if strings.HasSuffix(t, "es") && len(t) > 4 && strings.ContainsRune("lrndzj", rune(t[len(t)-3])) {
				t = t[:len(t)-2]
			} else if strings.HasSuffix(t, "s") && !strings.HasSuffix(t, "ss") {
				t = t[:len(t)-1]
			}
		}
		out = append(out, t)
	}
	return out
}

type Chunk struct {
	Index int
	Text  string
}

var paragraphs = regexp.MustCompile(`\n{2,}`)
var sentences = regexp.MustCompile(`[^.!?\n]+[.!?]*\s*|\n`)

func ChunkText(text string, size, overlap int) []Chunk {
	if size <= 0 {
		size = 1200
	}
	if overlap < 0 {
		overlap = 150
	}
	clean := strings.TrimSpace(strings.ReplaceAll(text, "\r", ""))
	if clean == "" {
		return []Chunk{}
	}
	pieces := []string{}
	for _, p := range paragraphs.Split(clean, -1) {
		if jsLen(p) <= size {
			pieces = append(pieces, p)
			continue
		}
		cur := ""
		for _, s := range sentences.FindAllString(p, -1) {
			r := []rune(s)
			if len(r) > size {
				if cur != "" {
					pieces = append(pieces, cur)
				}
				cur = ""
				for i := 0; i < len(r); i += size {
					pieces = append(pieces, string(r[i:min(i+size, len(r))]))
				}
				continue
			}
			if cur != "" && jsLen(cur+s) > size {
				pieces = append(pieces, cur)
				cur = s
			} else {
				cur += s
			}
		}
		if cur != "" {
			pieces = append(pieces, cur)
		}
	}
	chunks := []Chunk{}
	cur := ""
	for _, p := range pieces {
		joined := p
		if cur != "" {
			joined = cur + "\n\n" + p
		}
		if cur != "" && jsLen(joined) > size {
			chunks = append(chunks, Chunk{len(chunks), strings.TrimSpace(cur)})
			tail := ""
			r := []rune(cur)
			if overlap > 0 && len(r) > overlap {
				tail = string(r[len(r)-overlap:])
				if i := strings.Index(tail, " "); i > 0 {
					tail = tail[i+1:]
				}
			}
			if tail != "" {
				cur = tail + "\n\n" + p
			} else {
				cur = p
			}
		} else {
			cur = joined
		}
	}
	if strings.TrimSpace(cur) != "" {
		chunks = append(chunks, Chunk{len(chunks), strings.TrimSpace(cur)})
	}
	return chunks
}

type Document struct {
	ID, Path, Text string
	Boost          float64
}
type indexedChunk struct {
	Document
	Chunk
	TF     map[string]int
	Length int
	Names  map[string]bool
}
type Index struct {
	chunks []indexedChunk
	df     map[string]int
	avg    float64
}

func BuildIndex(docs []Document, chunkSize, overlap int) Index {
	idx := Index{df: map[string]int{}}
	total := 0
	for _, d := range docs {
		names := map[string]bool{}
		for _, t := range Tokenize(d.Path) {
			names[t] = true
		}
		if d.Boost == 0 {
			d.Boost = 1
		}
		for _, ch := range ChunkText(d.Text, chunkSize, overlap) {
			terms := Tokenize(ch.Text)
			tf := map[string]int{}
			for _, t := range terms {
				tf[t]++
			}
			for t := range tf {
				idx.df[t]++
			}
			idx.chunks = append(idx.chunks, indexedChunk{d, ch, tf, len(terms), names})
			total += len(terms)
		}
	}
	if len(idx.chunks) > 0 {
		idx.avg = float64(total) / float64(len(idx.chunks))
	}
	return idx
}

type SearchResult struct {
	DocID      string  `json:"docId"`
	Path       string  `json:"path"`
	ChunkIndex int     `json:"chunkIndex"`
	Score      float64 `json:"score"`
	Text       string  `json:"text"`
}

func Search(idx Index, query string, limit, perDoc int) []SearchResult {
	if limit <= 0 {
		limit = 8
	}
	if perDoc <= 0 {
		perDoc = 3
	}
	terms := []string{}
	seen := map[string]bool{}
	for _, t := range Tokenize(query) {
		if !seen[t] {
			terms = append(terms, t)
			seen[t] = true
		}
	}
	out := []SearchResult{}
	n := len(idx.chunks)
	for _, ch := range idx.chunks {
		score := 0.
		for _, t := range terms {
			idf := math.Log(1 + (float64(n-idx.df[t])+.5)/(float64(idx.df[t])+.5))
			if f := ch.TF[t]; f > 0 {
				avg := idx.avg
				if avg == 0 {
					avg = 1
				}
				score += idf * float64(f) * 2.2 / (float64(f) + 1.2*(.25+.75*float64(ch.Length)/avg))
			}
			if ch.Names[t] {
				score += 1.5
			}
		}
		score *= ch.Document.Boost
		if score > 0 {
			out = append(out, SearchResult{ch.ID, ch.Path, ch.Index, score, ch.Chunk.Text})
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Score == out[j].Score {
			return out[i].ChunkIndex < out[j].ChunkIndex
		}
		return out[i].Score > out[j].Score
	})
	filtered := []SearchResult{}
	used := map[string]int{}
	for _, r := range out {
		if used[r.DocID] >= perDoc {
			continue
		}
		used[r.DocID]++
		r.Score = math.Round(r.Score*10000) / 10000
		filtered = append(filtered, r)
		if len(filtered) >= limit {
			break
		}
	}
	return filtered
}
