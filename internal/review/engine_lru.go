package review

import "container/list"

type lruItem struct {
	key  string
	size int
	blob []byte
	file *cachedFile
}

type lru struct {
	max, bytes int
	order      *list.List
	byKey      map[string]*list.Element
}

func newLRU(max int) lru {
	return lru{max: max, order: list.New(), byKey: map[string]*list.Element{}}
}

func (c *lru) get(key string) *lruItem {
	el, ok := c.byKey[key]
	if !ok {
		return nil
	}
	c.order.MoveToFront(el)
	return el.Value.(*lruItem)
}

func (c *lru) put(key string, it lruItem) {
	if it.size > c.max/4 {
		c.remove(key)
		return
	}
	c.remove(key)
	it.key = key
	c.byKey[key] = c.order.PushFront(&it)
	c.bytes += it.size
	for c.bytes > c.max {
		c.remove(c.order.Back().Value.(*lruItem).key)
	}
}

func (c *lru) remove(key string) {
	el, ok := c.byKey[key]
	if !ok {
		return
	}
	c.bytes -= el.Value.(*lruItem).size
	c.order.Remove(el)
	delete(c.byKey, key)
}
