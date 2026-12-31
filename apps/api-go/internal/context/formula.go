package context

import (
	"math"
	"regexp"
	"strconv"
	"strings"
)

var formulaToken = regexp.MustCompile(`^\s*(?:(\d+(?:\.\d+)?(?:E[+-]?\d+)?%?)|(\$?[A-Z]{1,3}\$?\d+)|([A-Z][A-Z0-9.]*)\s*\(|([-+*/^(),;:]))`)

type token struct{ k, v string }
type lookup func(string) (float64, bool, bool) // value, numeric, valid
func evaluateFormula(s string, get lookup) (result float64, ok bool) {
	defer func() {
		if recover() != nil {
			result = 0
			ok = false
		}
	}()
	s = strings.ToUpper(strings.TrimPrefix(s, "="))
	if len(s) > 4096 {
		return 0, false
	}
	ts := []token{}
	for strings.TrimSpace(s) != "" {
		m := formulaToken.FindStringSubmatch(s)
		if m == nil {
			return 0, false
		}
		s = s[len(m[0]):]
		switch {
		case m[1] != "":
			ts = append(ts, token{"num", m[1]})
		case m[2] != "":
			ts = append(ts, token{"ref", strings.ReplaceAll(m[2], "$", "")})
		case m[3] != "":
			ts = append(ts, token{"fn", m[3]})
		default:
			ts = append(ts, token{"op", strings.ReplaceAll(m[4], ";", ",")})
		}
	}
	i := 0
	peek := func() token {
		if i < len(ts) {
			return ts[i]
		}
		return token{}
	}
	take := func(v string) token {
		t := peek()
		if t.k == "" || v != "" && v != t.v {
			panic("syntax")
		}
		i++
		return t
	}
	var expr, term, power, unary, primary func() float64
	primary = func() float64 {
		t := take("")
		switch t.k {
		case "num":
			n, e := strconv.ParseFloat(strings.TrimSuffix(t.v, "%"), 64)
			if e != nil {
				panic("number")
			}
			if strings.HasSuffix(t.v, "%") {
				n /= 100
			}
			return n
		case "ref":
			n, num, valid := get(t.v)
			if !valid || !num {
				panic("reference")
			}
			return n
		case "fn":
			vals := []float64{}
			if peek().v != ")" {
				for {
					if peek().k == "ref" && i+1 < len(ts) && ts[i+1].v == ":" {
						a := take("").v
						take(":")
						b := take("").v
						c1, r1 := refParts(a)
						c2, r2 := refParts(b)
						if int64(abs(c2-c1)+1)*int64(abs(r2-r1)+1) > 100000 {
							panic("range")
						}
						for r := min(r1, r2); r <= max(r1, r2); r++ {
							for c := min(c1, c2); c <= max(c1, c2); c++ {
								n, num, valid := get(colName(c) + strconv.Itoa(r))
								if !valid {
									panic("range reference")
								}
								if num {
									vals = append(vals, n)
								}
							}
						}
					} else {
						vals = append(vals, expr())
					}
					if peek().v != "," {
						break
					}
					take(",")
				}
			}
			take(")")
			sum := 0.
			for _, n := range vals {
				sum += n
			}
			switch t.v {
			case "SUM":
				return sum
			case "COUNT":
				return float64(len(vals))
			case "AVERAGE":
				if len(vals) > 0 {
					return sum / float64(len(vals))
				}
			case "MIN", "MAX":
				if len(vals) == 0 {
					return 0
				}
				n := vals[0]
				for _, v := range vals[1:] {
					if t.v == "MIN" {
						n = math.Min(n, v)
					} else {
						n = math.Max(n, v)
					}
				}
				return n
			case "ABS":
				if len(vals) == 1 {
					return math.Abs(vals[0])
				}
			case "ROUND":
				if len(vals) == 1 || len(vals) == 2 {
					f := 1.
					if len(vals) == 2 {
						f = math.Pow(10, vals[1])
					}
					return math.Round(vals[0]*f) / f
				}
			}
			panic("function")
		case "op":
			if t.v == "(" {
				n := expr()
				take(")")
				return n
			}
		}
		panic("syntax")
	}
	unary = func() float64 {
		if peek().v == "-" {
			take("")
			return -unary()
		}
		if peek().v == "+" {
			take("")
			return unary()
		}
		return primary()
	}
	power = func() float64 {
		n := unary()
		if peek().v == "^" {
			take("")
			return math.Pow(n, power())
		}
		return n
	}
	term = func() float64 {
		n := power()
		for peek().v == "*" || peek().v == "/" {
			op := take("").v
			v := power()
			if op == "*" {
				n *= v
			} else {
				n /= v
			}
		}
		return n
	}
	expr = func() float64 {
		n := term()
		for peek().v == "+" || peek().v == "-" {
			op := take("").v
			v := term()
			if op == "+" {
				n += v
			} else {
				n -= v
			}
		}
		return n
	}
	result = expr()
	return result, i == len(ts) && !math.IsNaN(result) && !math.IsInf(result, 0)
}
func abs(n int) int {
	if n < 0 {
		return -n
	}
	return n
}
func refParts(s string) (int, int) {
	i := 0
	for i < len(s) && s[i] >= 'A' && s[i] <= 'Z' {
		i++
	}
	r, e := strconv.Atoi(s[i:])
	if e != nil || r <= 0 || r > 1048576 {
		panic("reference")
	}
	return colIndex(s) + 1, r
}
func colName(c int) string {
	s := ""
	for c > 0 {
		c--
		s = string(rune('A'+c%26)) + s
		c /= 26
	}
	return s
}
