package cynefin

import "tuios.dev/sketch/internal/diagrams/common"

type CynefinDomain struct {
	name  DomainName
	items []string
}

type CynefinTransition struct {
	from  DomainName
	to    DomainName
	label string
}

type CynefinModel struct {
	metadata    common.Metadata
	domains     map[DomainName]*CynefinDomain
	transitions []CynefinTransition
}

type CynefinDb struct {
	domains     map[DomainName]*CynefinDomain
	transitions []CynefinTransition
}

func (db *CynefinDb) setDomains(blocks []DomainBlockAst) {
	for _, block := range blocks {
		db.domains[block.domain] = &CynefinDomain{name: block.domain, items: block.items}
	}
}

func (db *CynefinDb) setTransitions(transitions []TransitionAst) {
	db.transitions = nil
	for _, t := range transitions {
		if t.from != t.to {
			db.transitions = append(db.transitions, CynefinTransition(t))
		}
	}
}

func buildCynefin(ast *CynefinAst, title string) *CynefinModel {
	db := &CynefinDb{domains: map[DomainName]*CynefinDomain{}}
	db.setDomains(ast.domains)
	db.setTransitions(ast.transitions)
	return &CynefinModel{metadata: ast.metadata.Resolve(title), domains: db.domains, transitions: db.transitions}
}
