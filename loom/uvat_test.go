package loom

import uv "github.com/charmbracelet/ultraviolet"

func (b *Buffer) uvAt(x, y int) *uv.Cell { return &b.sync()[y][x] }
