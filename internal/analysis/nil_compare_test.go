package analysis_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/hirebrianm/gobigo/internal/analysis"
	"github.com/hirebrianm/gobigo/internal/source"
	"github.com/hirebrianm/gobigo/internal/syntax"
)

const nodeDef = "type Node struct{next *Node; Size int}"

func TestNilComparison(t *testing.T) {
	for _, tc := range []struct {
		parameter, expression string
		iface                 bool
	}{
		{"p *Node", "p == nil", false},
		{"p *Node", "((nil)) != (p.next)", false},
		{"p []byte", "nil == p", false},
		{"p map[string]int", "p != nil", false},
		{"p chan int", "(p) == (((nil)))", false},
		{"p any", "p == nil", true},
		{"p error", "nil != p", true},
		{"p interface{ Read() }", "nil == p", true},
	} {
		src := decl(nodeDef, "func Test("+tc.parameter+")bool{return "+tc.expression+"}")
		r, _ := analyzeSource(t, src)
		result := wantResult(t, r, src, analysis.TargetExpression, tc.expression)
		text := strings.Join(result.Time.Evidence, " ")
		if describeBound(result) != conditionalBound || len(result.Time.Assumptions) != 1 || !strings.Contains(result.Time.Assumptions[0], "predeclared nil") {
			t.Errorf("%s: %v, %s", tc.expression, result.Time, result.Reason)
		}
		if !strings.Contains(text, "without traversing") || strings.Contains(text, "dynamic type") != tc.iface {
			t.Errorf("%s: %s", tc.expression, text)
		}
	}
}

func TestNilGuardsAndComposition(t *testing.T) {
	src := decl(nodeDef,
		"func Guard(p *Node)int{if ((p))==((nil)){return 0};return p.Size}",
		"func Map(m map[int]bool)int{if nil!=m{return 1};return 0}",
		"func Channel(c chan int)int{if c==nil{return 0};return 1}",
		"func Interface(v any)int{if v==nil{return 0};return 1}",
		"func Both(p,q *Node)int{if p==nil||q==nil{return 0};return 1}",
		"func Either(p *Node,q *Node)bool{return p==nil||q==nil}",
		"func Chain(p *Node)bool{return p!=nil&&p.next!=nil}",
		"func Mixed(p *Node,xs []int)int{if p==nil&&len(xs)==0{return 0};return 1}")
	r, _ := analyzeSource(t, src)
	for _, name := range []string{"Guard", "Map", "Channel", "Interface", "Both", "Either", "Chain", "Mixed"} {
		v := declarationOf(t, r, name)
		count := 1
		if name == "Mixed" {
			count = 2
		}
		if describeBound(v) != conditionalBound || len(v.Time.Assumptions) != count {
			t.Errorf("%s: %s %v", name, v.Reason, v.Time)
		}
	}
	if resultAt(t, r, src, "if ((p))").Supported() || !resultAt(t, r, src, "return p.Size").Supported() {
		t.Error("guard, branch and declaration need separate bounds")
	}
}

func TestNilComparisonLimits(t *testing.T) {
	for _, body := range []string{
		"func X(p,q any)bool{return p==q}",
		"func X(p *Node,nil *Node)bool{return p==nil}",
		"func X()bool{return make([]byte,0)==nil}",
		"func X(s []*Node)bool{return s[0]==nil}",
		"func X(s []int)bool{return s[:]==nil}",
		"func X(n Node)bool{return &n==nil}",
		"func X(p **Node)bool{return *p==nil}",
		"func X(cb func())bool{return cb==nil}",
		"func X[T ~*int](p T)bool{return p==nil}",
		"func X(p *Node)int{if p.next==nil{return 0};return 1}",
		"func X(p,q *Node)int{if p==nil{return 0};return 1}",
		"func X(p *Node)int{if p.Size>0{return 0};return 1}",
		"func X(p *Node)bool{return p<nil}",
		"func X()bool{return nil==nil}",
		"func X(s string)bool{return s==nil}",
	} {
		r, _ := analyzeSource(t, decl(nodeDef, body))
		if declarationOf(t, r, "X").Time.Supported() {
			t.Error(body)
		}
	}
}

func TestNilBinding(t *testing.T) {
	files, set := syntax.DiscoverTogether([]source.Snapshot{
		packageInput("test.go", "func X(p *Node)bool{return p==nil}"),
		packageInput("types.go", nodeDef), packageInput("shadow.go", "var nil *Node"),
	})
	r := declarationOf(t, packageReports(t, files[:2], set)[0], "X")
	if describeBound(r) != conditionalBound || !slices.Equal(r.Time.Assumptions, []string{"no file outside the checked set shadows the predeclared nil"}) {
		t.Error(r.Time)
	}
	if declarationOf(t, packageReports(t, files, set)[0], "X").Supported() {
		t.Error("treated variable as predeclared nil")
	}
	// An ordinary scalar variable named nil can still participate in arithmetic.
	single, _ := analyzeSource(t, decl("func X(nil int)bool{return nil==0}"))
	if describeBound(declarationOf(t, single, "X")) != establishedBound {
		t.Error("lost ordinary scalar comparison")
	}
}
