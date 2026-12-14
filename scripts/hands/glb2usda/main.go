// Command glb2usda converts the robot hand's glTF binary (a rigid rig: named
// nodes with meshes, PBR factor materials, no textures) to ASCII USD, which
// usdzip packs for RealityKit. -mirror writes the left hand: the model
// reflected in x, with its triangles' winding and normals kept outward, so
// it needs no negative scale.
//
//	go run ./scripts/hands/glb2usda [-mirror] robot_hand.glb robot_hand.usda
package main

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"math"
	"os"
	"regexp"
	"strings"
)

type gltf struct {
	Scene  int `json:"scene"`
	Scenes []struct {
		Nodes []int `json:"nodes"`
	} `json:"scenes"`
	Nodes []struct {
		Name        string    `json:"name"`
		Mesh        *int      `json:"mesh"`
		Children    []int     `json:"children"`
		Translation []float64 `json:"translation"`
		Rotation    []float64 `json:"rotation"`
		Scale       []float64 `json:"scale"`
		Matrix      []float64 `json:"matrix"`
	} `json:"nodes"`
	Meshes []struct {
		Primitives []struct {
			Attributes map[string]int `json:"attributes"`
			Indices    *int           `json:"indices"`
			Material   *int           `json:"material"`
		} `json:"primitives"`
	} `json:"meshes"`
	Materials []struct {
		Name        string    `json:"name"`
		DoubleSided bool      `json:"doubleSided"`
		Emissive    []float64 `json:"emissiveFactor"`
		PBR         struct {
			BaseColor []float64 `json:"baseColorFactor"`
			Metallic  *float64  `json:"metallicFactor"`
			Roughness *float64  `json:"roughnessFactor"`
		} `json:"pbrMetallicRoughness"`
		Extensions map[string]map[string]float64 `json:"extensions"`
	} `json:"materials"`
	Accessors []struct {
		BufferView    int    `json:"bufferView"`
		ByteOffset    int    `json:"byteOffset"`
		ComponentType int    `json:"componentType"`
		Count         int    `json:"count"`
		Type          string `json:"type"`
	} `json:"accessors"`
	BufferViews []struct {
		ByteOffset int `json:"byteOffset"`
		ByteLength int `json:"byteLength"`
		ByteStride int `json:"byteStride"`
	} `json:"bufferViews"`
}

var (
	doc    gltf
	bin    []byte
	out    bytes.Buffer
	mirror = flag.Bool("mirror", false, "reflect the model in x (the left hand)")
)

func main() {
	flag.Parse()
	if flag.NArg() != 2 {
		log.Fatal("usage: glb2usda [-mirror] in.glb out.usda")
	}
	data, err := os.ReadFile(flag.Arg(0))
	if err != nil {
		log.Fatal(err)
	}
	if string(data[:4]) != "glTF" {
		log.Fatal("not a glTF binary")
	}
	off := 12
	for off < len(data) {
		n := int(binary.LittleEndian.Uint32(data[off:]))
		kind := string(data[off+4 : off+8])
		chunk := data[off+8 : off+8+n]
		switch kind {
		case "JSON":
			if err := json.Unmarshal(chunk, &doc); err != nil {
				log.Fatal(err)
			}
		case "BIN\x00":
			bin = chunk
		}
		off += 8 + n
	}
	roots := doc.Scenes[doc.Scene].Nodes
	if len(roots) != 1 {
		log.Fatal("expected one root node")
	}
	root := ident(doc.Nodes[roots[0]].Name)
	fmt.Fprintf(&out, "#usda 1.0\n(\n    defaultPrim = %q\n    metersPerUnit = 1\n    upAxis = \"Y\"\n)\n\n", root)
	node(roots[0], 0, "/"+root)
	if err := os.WriteFile(flag.Arg(1), out.Bytes(), 0o644); err != nil {
		log.Fatal(err)
	}
}

var nonIdent = regexp.MustCompile(`[^A-Za-z0-9_]`)

func ident(s string) string {
	s = nonIdent.ReplaceAllString(s, "_")
	if s == "" || (s[0] >= '0' && s[0] <= '9') {
		s = "_" + s
	}
	return s
}

func pad(depth int) string { return strings.Repeat("    ", depth) }

// node writes node i as an Xform at path, its meshes and children inside;
// the root also holds the materials.
func node(i, depth int, path string) {
	n := doc.Nodes[i]
	p := pad(depth)
	fmt.Fprintf(&out, "%sdef Xform %q\n%s{\n", p, ident(n.Name), p)
	m := localMatrix(i)
	if *mirror {
		// S M S with S = diag(-1, 1, 1).
		for r := 0; r < 3; r++ {
			for c := 0; c < 3; c++ {
				if (r == 0) != (c == 0) {
					m[r*4+c] = -m[r*4+c]
				}
			}
		}
		m[12] = -m[12]
	}
	fmt.Fprintf(&out, "%s    matrix4d xformOp:transform = %s\n", p, matrix(m))
	fmt.Fprintf(&out, "%s    uniform token[] xformOpOrder = [\"xformOp:transform\"]\n", p)
	if depth == 0 {
		materials(depth+1, path)
	}
	if n.Mesh != nil {
		for k, prim := range doc.Meshes[*n.Mesh].Primitives {
			mesh(depth+1, fmt.Sprintf("mesh_%d", k), prim.Attributes, prim.Indices, prim.Material, rootPath(path))
		}
	}
	for _, c := range n.Children {
		node(c, depth+1, path+"/"+ident(doc.Nodes[c].Name))
	}
	fmt.Fprintf(&out, "%s}\n", p)
}

func rootPath(path string) string {
	if i := strings.Index(path[1:], "/"); i >= 0 {
		return path[:i+1]
	}
	return path
}

// localMatrix is node i's transform in USD's row-vector layout.
func localMatrix(i int) [16]float64 {
	n := doc.Nodes[i]
	if len(n.Matrix) == 16 {
		var m [16]float64
		copy(m[:], n.Matrix) // glTF column-major = USD row-major rows
		return m
	}
	t := []float64{0, 0, 0}
	if len(n.Translation) == 3 {
		t = n.Translation
	}
	q := []float64{0, 0, 0, 1}
	if len(n.Rotation) == 4 {
		q = n.Rotation
	}
	s := []float64{1, 1, 1}
	if len(n.Scale) == 3 {
		s = n.Scale
	}
	x, y, z, w := q[0], q[1], q[2], q[3]
	// Column-vector rotation R; USD rows are R's columns scaled.
	r := [9]float64{
		1 - 2*(y*y+z*z), 2 * (x*y - z*w), 2 * (x*z + y*w),
		2 * (x*y + z*w), 1 - 2*(x*x+z*z), 2 * (y*z - x*w),
		2 * (x*z - y*w), 2 * (y*z + x*w), 1 - 2*(x*x+y*y),
	}
	var m [16]float64
	for row := 0; row < 3; row++ {
		for col := 0; col < 3; col++ {
			m[row*4+col] = r[col*3+row] * s[row]
		}
	}
	m[12], m[13], m[14], m[15] = t[0], t[1], t[2], 1
	return m
}

func matrix(m [16]float64) string {
	var rows []string
	for r := 0; r < 4; r++ {
		rows = append(rows, fmt.Sprintf("(%s, %s, %s, %s)", f(m[r*4]), f(m[r*4+1]), f(m[r*4+2]), f(m[r*4+3])))
	}
	return "( " + strings.Join(rows, ", ") + " )"
}

func f(v float64) string {
	if math.Abs(v) < 1e-12 {
		return "0"
	}
	return fmt.Sprintf("%.7g", v)
}

func floats(acc int) ([]float64, int) {
	a := doc.Accessors[acc]
	bv := doc.BufferViews[a.BufferView]
	comps := map[string]int{"SCALAR": 1, "VEC2": 2, "VEC3": 3, "VEC4": 4}[a.Type]
	size := map[int]int{5120: 1, 5121: 1, 5122: 2, 5123: 2, 5125: 4, 5126: 4}[a.ComponentType]
	stride := bv.ByteStride
	if stride == 0 {
		stride = comps * size
	}
	base := bv.ByteOffset + a.ByteOffset
	vals := make([]float64, 0, a.Count*comps)
	for i := 0; i < a.Count; i++ {
		for c := 0; c < comps; c++ {
			o := base + i*stride + c*size
			var v float64
			switch a.ComponentType {
			case 5126:
				v = float64(math.Float32frombits(binary.LittleEndian.Uint32(bin[o:])))
			case 5125:
				v = float64(binary.LittleEndian.Uint32(bin[o:]))
			case 5123:
				v = float64(binary.LittleEndian.Uint16(bin[o:]))
			case 5121:
				v = float64(bin[o])
			default:
				log.Fatalf("component type %d", a.ComponentType)
			}
			vals = append(vals, v)
		}
	}
	return vals, comps
}

func tuples(vals []float64, comps int) string {
	var b strings.Builder
	b.WriteString("[")
	for i := 0; i < len(vals); i += comps {
		if i > 0 {
			b.WriteString(", ")
		}
		b.WriteString("(")
		for c := 0; c < comps; c++ {
			if c > 0 {
				b.WriteString(", ")
			}
			b.WriteString(f(vals[i+c]))
		}
		b.WriteString(")")
	}
	b.WriteString("]")
	return b.String()
}

func ints(vals []float64) string {
	parts := make([]string, len(vals))
	for i, v := range vals {
		parts[i] = fmt.Sprint(int(v))
	}
	return "[" + strings.Join(parts, ", ") + "]"
}

func mesh(depth int, name string, attrs map[string]int, indices, material *int, root string) {
	p := pad(depth)
	pos, _ := floats(attrs["POSITION"])
	var idx []float64
	if indices != nil {
		idx, _ = floats(*indices)
	} else {
		for i := 0; i < len(pos)/3; i++ {
			idx = append(idx, float64(i))
		}
	}
	if *mirror {
		for i := 0; i < len(pos); i += 3 {
			pos[i] = -pos[i]
		}
		for i := 0; i+2 < len(idx); i += 3 {
			idx[i+1], idx[i+2] = idx[i+2], idx[i+1]
		}
	}
	counts := make([]float64, len(idx)/3)
	for i := range counts {
		counts[i] = 3
	}
	fmt.Fprintf(&out, "%sdef Mesh %q\n%s{\n", p, name, p)
	fmt.Fprintf(&out, "%s    uniform token subdivisionScheme = \"none\"\n", p)
	fmt.Fprintf(&out, "%s    uniform token orientation = \"rightHanded\"\n", p)
	fmt.Fprintf(&out, "%s    point3f[] points = %s\n", p, tuples(pos, 3))
	fmt.Fprintf(&out, "%s    int[] faceVertexCounts = %s\n", p, ints(counts))
	fmt.Fprintf(&out, "%s    int[] faceVertexIndices = %s\n", p, ints(idx))
	if nrm, ok := attrs["NORMAL"]; ok {
		nv, _ := floats(nrm)
		if *mirror {
			for i := 0; i < len(nv); i += 3 {
				nv[i] = -nv[i]
			}
		}
		fmt.Fprintf(&out, "%s    normal3f[] normals = %s (\n%s        interpolation = \"vertex\"\n%s    )\n", p, tuples(nv, 3), p, p)
	}
	if material != nil {
		mat := doc.Materials[*material]
		if mat.DoubleSided {
			fmt.Fprintf(&out, "%s    uniform bool doubleSided = 1\n", p)
		}
		fmt.Fprintf(&out, "%s    rel material:binding = <%s/Materials/%s>\n", p, root, ident(mat.Name))
	}
	fmt.Fprintf(&out, "%s}\n", p)
}

func materials(depth int, root string) {
	p := pad(depth)
	fmt.Fprintf(&out, "%sdef Scope \"Materials\"\n%s{\n", p, p)
	for _, m := range doc.Materials {
		name := ident(m.Name)
		base := []float64{1, 1, 1, 1}
		if len(m.PBR.BaseColor) == 4 {
			base = m.PBR.BaseColor
		}
		metal, rough := 1.0, 1.0
		if m.PBR.Metallic != nil {
			metal = *m.PBR.Metallic
		}
		if m.PBR.Roughness != nil {
			rough = *m.PBR.Roughness
		}
		emit := []float64{0, 0, 0}
		if len(m.Emissive) == 3 {
			strength := 1.0
			if e, ok := m.Extensions["KHR_materials_emissive_strength"]; ok {
				strength = e["emissiveStrength"]
			}
			emit = []float64{m.Emissive[0] * strength, m.Emissive[1] * strength, m.Emissive[2] * strength}
		}
		opacity := base[3]
		if t, ok := m.Extensions["KHR_materials_transmission"]; ok {
			opacity = 1 - 0.7*t["transmissionFactor"]
		}
		path := fmt.Sprintf("%s/Materials/%s", root, name)
		q := pad(depth + 1)
		fmt.Fprintf(&out, "%sdef Material %q\n%s{\n", q, name, q)
		fmt.Fprintf(&out, "%s    token outputs:surface.connect = <%s/Surface.outputs:surface>\n", q, path)
		fmt.Fprintf(&out, "%s    def Shader \"Surface\"\n%s    {\n", q, q)
		r := q + "        "
		fmt.Fprintf(&out, "%suniform token info:id = \"UsdPreviewSurface\"\n", r)
		fmt.Fprintf(&out, "%scolor3f inputs:diffuseColor = (%s, %s, %s)\n", r, f(base[0]), f(base[1]), f(base[2]))
		fmt.Fprintf(&out, "%sfloat inputs:metallic = %s\n", r, f(metal))
		fmt.Fprintf(&out, "%sfloat inputs:roughness = %s\n", r, f(rough))
		fmt.Fprintf(&out, "%scolor3f inputs:emissiveColor = (%s, %s, %s)\n", r, f(emit[0]), f(emit[1]), f(emit[2]))
		if c, ok := m.Extensions["KHR_materials_clearcoat"]; ok {
			fmt.Fprintf(&out, "%sfloat inputs:clearcoat = %s\n", r, f(c["clearcoatFactor"]))
			fmt.Fprintf(&out, "%sfloat inputs:clearcoatRoughness = %s\n", r, f(c["clearcoatRoughnessFactor"]))
		}
		fmt.Fprintf(&out, "%sfloat inputs:opacity = %s\n", r, f(opacity))
		fmt.Fprintf(&out, "%stoken outputs:surface\n", r)
		fmt.Fprintf(&out, "%s    }\n%s}\n", q, q)
	}
	fmt.Fprintf(&out, "%s}\n", p)
}
