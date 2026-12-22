package review

import "container/list"

type lruItem struct {
	key  string
	size int
	blob []byte
	file *cachedFile
}

type lru struct {
	max, bytes    int
	files         int
	fileEvictions uint64
	order         *list.List
	byKey         map[string]*list.Element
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
	if it.file != nil {
		c.files++
	}
	for c.bytes > c.max {
		back := c.order.Back().Value.(*lruItem)
		if back.file != nil {
			c.fileEvictions++
		}
		c.remove(back.key)
	}
}

func (c *lru) remove(key string) {
	el, ok := c.byKey[key]
	if !ok {
		return
	}
	it := el.Value.(*lruItem)
	c.bytes -= it.size
	if it.file != nil {
		c.files--
	}
	c.order.Remove(el)
	delete(c.byKey, key)
}
