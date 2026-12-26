package class

import "tuios.dev/sketch/internal/diagrams/common"

// RelationEnd is a relationType number, or NONE for pele's 'none'.
type RelationEnd = int

const NONE RelationEnd = -1

type ClassNode struct {
	ID          string
	Type        string
	Label       string
	CssClasses  string
	Methods     []*ClassMember
	Members     []*ClassMember
	Annotations []string
	Styles      []string
	Parent      *string
	// "" for none.
	Link         string
	LinkTarget   string
	HaveCallback bool
	// "" for none.
	Tooltip string
}

type Relation struct {
	Type1    RelationEnd
	Type2    RelationEnd
	LineType int
}

type ClassRelation struct {
	ID1            string
	ID2            string
	RelationTitle1 string
	RelationTitle2 string
	Title          *string
	Relation       Relation
}

type ClassNote struct {
	ID     string
	Class  *string
	Text   string
	Index  int
	Parent *string
}

type ClassInterface struct {
	ID      string
	Label   string
	ClassID string
}

type NamespaceNode struct {
	ID       string
	Label    string
	Classes  *common.OrderedMap[*ClassNode]
	Notes    *common.OrderedMap[*ClassNote]
	Children *common.OrderedMap[*NamespaceNode]
	Parent   *string
	// False for the ancestors created on the way to a dotted name such as `A.B.C`.
	Explicit bool
}

type StyleClass struct {
	ID         string
	Styles     []string
	TextStyles []string
}
