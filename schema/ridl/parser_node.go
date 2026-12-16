package ridl

// NodeType represents the type of a parser tree node.
type NodeType uint

const (
	RootNodeType NodeType = iota
	TokenNodeType
	DefinitionNodeType
	ImportNodeType
	EnumNodeType
	StructNodeType
	ErrorNodeType
	ArgumentNodeType
	MethodNodeType
	ServiceNodeType
	AnnotationType
	TypeAliasNodeType
	ErrorFieldsNodeType
)

// Node represents a parser tree node
type Node interface {
	Start() int
	End() int
	Type() NodeType
}

type node struct {
	children []Node

	start int
	end   int
}

func (n *node) End() int {
	return n.end
}

func (n *node) Start() int {
	return n.start
}

func (n *node) Push(child Node) {
	n.children = append(n.children, child)
}

func (n *node) Children() []Node {
	return n.children
}

func (n *node) Filter(nt NodeType) []Node {
	matches := make([]Node, 0, len(n.children))
	for i := 0; i < len(n.children); i++ {
		if n.children[i].Type() == nt {
			matches = append(matches, n.children[i])
		}
	}
	return matches
}

type RootNode struct {
	node
}

func (rn RootNode) Definitions() []*DefinitionNode {
	nodes := rn.Filter(DefinitionNodeType)

	definitionNodes := make([]*DefinitionNode, 0, len(nodes))
	for i := range nodes {
		definitionNodes = append(definitionNodes, nodes[i].(*DefinitionNode))
	}

	return definitionNodes
}

func (rn RootNode) Imports() []*ImportNode {
	nodes := rn.Filter(ImportNodeType)

	importNodes := make([]*ImportNode, 0, len(nodes))
	for i := range nodes {
		importNodes = append(importNodes, nodes[i].(*ImportNode))
	}

	return importNodes
}

func (rn RootNode) Structs() []*StructNode {
	nodes := rn.Filter(StructNodeType)

	structNodes := make([]*StructNode, 0, len(nodes))
	for i := range nodes {
		structNodes = append(structNodes, nodes[i].(*StructNode))
	}

	return structNodes
}

func (rn RootNode) Errors() []*ErrorNode {
	nodes := rn.Filter(ErrorNodeType)

	errorNodes := make([]*ErrorNode, 0, len(nodes))
	for i := range nodes {
		errorNodes = append(errorNodes, nodes[i].(*ErrorNode))
	}

	return errorNodes
}

// ErrorFields returns the bare `error` block: the global fields of every error.
func (rn RootNode) ErrorFields() []*ErrorFieldsNode {
	nodes := rn.Filter(ErrorFieldsNodeType)

	errorFieldsNodes := make([]*ErrorFieldsNode, 0, len(nodes))
	for i := range nodes {
		errorFieldsNodes = append(errorFieldsNodes, nodes[i].(*ErrorFieldsNode))
	}

	return errorFieldsNodes
}

func (rn RootNode) Enums() []*EnumNode {
	nodes := rn.Filter(EnumNodeType)

	enumNodes := make([]*EnumNode, 0, len(nodes))
	for i := range nodes {
		enumNodes = append(enumNodes, nodes[i].(*EnumNode))
	}

	return enumNodes
}

func (rn RootNode) TypeAliases() []*TypeAliasNode {
	nodes := rn.Filter(TypeAliasNodeType)

	typeAliasNodes := make([]*TypeAliasNode, 0, len(nodes))
	for i := range nodes {
		typeAliasNodes = append(typeAliasNodes, nodes[i].(*TypeAliasNode))
	}

	return typeAliasNodes
}

func (rn RootNode) Services() []*ServiceNode {
	nodes := rn.Filter(ServiceNodeType)

	serviceNodes := make([]*ServiceNode, 0, len(nodes))
	for i := range nodes {
		serviceNodes = append(serviceNodes, nodes[i].(*ServiceNode))
	}

	return serviceNodes
}

func (rn RootNode) Type() NodeType {
	return RootNodeType
}

type DefinitionNode struct {
	node

	leftNode  *TokenNode
	rightNode *TokenNode

	optional bool

	meta    []*DefinitionNode
	comment string
}

func (dn DefinitionNode) Meta() []*DefinitionNode {
	return dn.meta
}

func (dn DefinitionNode) Type() NodeType {
	return DefinitionNodeType
}

func (dn DefinitionNode) Left() *TokenNode {
	if dn.leftNode == nil {
		return invalidToken
	}
	return dn.leftNode
}

func (dn DefinitionNode) Right() *TokenNode {
	if dn.rightNode == nil {
		return invalidToken
	}
	return dn.rightNode
}

func (dn DefinitionNode) Optional() bool {
	return dn.optional
}

func (dn DefinitionNode) Comment() string { return dn.comment }

type TokenNode struct {
	node

	tok *token
}

var invalidToken = &TokenNode{
	tok: &token{tt: tokenInvalid},
}

func newTokenNode(tok *token) *TokenNode {
	return &TokenNode{
		node: node{
			start: tok.pos,
			end:   tok.pos + len(tok.val),
		},
		tok: tok,
	}
}

func (tn TokenNode) String() string {
	if tn.tok == nil {
		return ""
	}
	return tn.tok.val
}

func (tn TokenNode) Type() NodeType {
	return TokenNodeType
}

type ImportNode struct {
	node

	path    *TokenNode
	members []*TokenNode
}

func (in ImportNode) Members() []*TokenNode {
	return in.members
}

func (in ImportNode) Path() *TokenNode {
	if in.path == nil {
		return invalidToken
	}
	return in.path
}

func (in ImportNode) Type() NodeType {
	return ImportNodeType
}

type EnumNode struct {
	node

	name     *TokenNode
	enumType *TokenNode
	values   []*DefinitionNode
	comment  string
	line     int
}

func (en EnumNode) Type() NodeType {
	return EnumNodeType
}

func (en EnumNode) Name() *TokenNode {
	return en.name
}

func (en EnumNode) TypeName() *TokenNode {
	return en.enumType
}

func (en EnumNode) Values() []*DefinitionNode {
	return en.values
}

func (en EnumNode) Comments() string { return en.comment }

type StructNode struct {
	node

	name    *TokenNode
	fields  []*DefinitionNode
	comment string
	line    int
}

func (mn StructNode) Name() *TokenNode {
	return mn.name
}

func (mn *StructNode) Type() NodeType {
	return StructNodeType
}

func (mn *StructNode) Fields() []*DefinitionNode {
	return mn.fields
}

func (mn *StructNode) Comment() string { return mn.comment }

// fieldOwner is a node that holds `- name: type` lines: a struct, an error's
// details, or the bare error block.
type fieldOwner interface {
	Node
	addField(*DefinitionNode)
	lastField() *DefinitionNode
}

func (mn *StructNode) addField(f *DefinitionNode) { mn.fields = append(mn.fields, f) }

func (mn *StructNode) lastField() *DefinitionNode { return mn.fields[len(mn.fields)-1] }

type ErrorNode struct {
	node

	code       *TokenNode
	name       *TokenNode
	message    *TokenNode
	httpStatus *TokenNode
	details    []*DefinitionNode
}

func (en ErrorNode) Type() NodeType {
	return ErrorNodeType
}

func (en ErrorNode) Name() *TokenNode {
	return en.name
}

func (en *ErrorNode) Details() []*DefinitionNode {
	return en.details
}

func (en *ErrorNode) addField(f *DefinitionNode) { en.details = append(en.details, f) }

func (en *ErrorNode) lastField() *DefinitionNode { return en.details[len(en.details)-1] }

// ErrorFieldsNode is the bare `error` block: fields every error carries.
type ErrorFieldsNode struct {
	node

	fields []*DefinitionNode
	tok    *token
}

func (en *ErrorFieldsNode) Type() NodeType {
	return ErrorFieldsNodeType
}

func (en *ErrorFieldsNode) Fields() []*DefinitionNode {
	return en.fields
}

func (en *ErrorFieldsNode) addField(f *DefinitionNode) { en.fields = append(en.fields, f) }

func (en *ErrorFieldsNode) lastField() *DefinitionNode { return en.fields[len(en.fields)-1] }

type ArgumentNode struct {
	node

	name         *TokenNode
	argumentType *TokenNode
	optional     bool

	inlineStruct *TokenNode
}

func (an *ArgumentNode) Name() *TokenNode {
	if an.name == nil {
		return invalidToken
	}
	return an.name
}

func (an *ArgumentNode) TypeName() *TokenNode {
	if an.argumentType == nil {
		return invalidToken
	}
	return an.argumentType
}

func (an *ArgumentNode) Optional() bool {
	return an.optional
}

func (an *ArgumentNode) Type() NodeType {
	return ArgumentNodeType
}

type AnnotationNode struct {
	annotationType *TokenNode
	value          *TokenNode
}

func (a *AnnotationNode) AnnotationType() *TokenNode {
	return a.annotationType
}

func (a *AnnotationNode) Value() *TokenNode {
	return a.value
}

type MethodNode struct {
	name *TokenNode

	proxy bool

	comment     string
	annotations []*AnnotationNode
	inputs      argumentList
	outputs     argumentList
	errors      []*TokenNode // List of error names this method can throw

	routes []*RouteNode // `+ GET /users/{userId}` lines, in declaration order

	// Method-level `+ success 200|201` option line. Fills every route of the
	// method; nil means the default (200) applies.
	successCodes []*TokenNode
}

func (mn *MethodNode) SuccessCodes() []*TokenNode {
	return mn.successCodes
}

func (mn *MethodNode) Name() *TokenNode {
	return mn.name
}

func (mn *MethodNode) Proxy() bool {
	return mn.proxy
}

func (mn *MethodNode) StreamInput() bool {
	return mn.inputs.stream
}

func (mn *MethodNode) StreamOutput() bool {
	return mn.outputs.stream
}

func (mn *MethodNode) Inputs() []*ArgumentNode {
	return mn.inputs.arguments
}

func (mn *MethodNode) Outputs() []*ArgumentNode {
	return mn.outputs.arguments
}

func (mn *MethodNode) Comment() string {
	return mn.comment
}

func (mn *MethodNode) Errors() []*TokenNode {
	return mn.errors
}

func (mn *MethodNode) Annotations() []*AnnotationNode {
	return mn.annotations
}

func (mn *MethodNode) Routes() []*RouteNode {
	return mn.routes
}

type RouteNode struct {
	verb    *TokenNode
	path    *TokenNode
	success []*TokenNode // method-level `+ success 200|201`, applied to every route
}

func (rn *RouteNode) Verb() *TokenNode {
	return rn.verb
}

func (rn *RouteNode) Path() *TokenNode {
	return rn.path
}

func (rn *RouteNode) Success() []*TokenNode {
	return rn.success
}

type ServiceNode struct {
	node

	name              *TokenNode
	methods           []*MethodNode
	methodAnnotations []*AnnotationNode
	comment           string
}

func (sn ServiceNode) Type() NodeType {
	return ServiceNodeType
}

func (sn ServiceNode) Name() *TokenNode {
	return sn.name
}

func (sn ServiceNode) Methods() []*MethodNode {
	return sn.methods
}

func (sn ServiceNode) Comment() string { return sn.comment }

type TypeAliasNode struct {
	node

	name      *TokenNode
	aliasType *TokenNode
	meta      []*DefinitionNode
	comment   string
	line      int
}

func (tn TypeAliasNode) Type() NodeType {
	return TypeAliasNodeType
}

func (tn TypeAliasNode) Name() *TokenNode {
	return tn.name
}

func (tn TypeAliasNode) TypeName() *TokenNode {
	return tn.aliasType
}

func (tn TypeAliasNode) Meta() []*DefinitionNode { return tn.meta }

func (tn TypeAliasNode) Comments() string { return tn.comment }

type argumentList struct {
	stream bool

	arguments []*ArgumentNode
}
