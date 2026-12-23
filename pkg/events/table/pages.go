package table

import (
	"unsafe"

	"github.com/chattocorp/chatto/pkg/events/internal/memsize"
)

const pageSize = 256

// pages is a list in blocks of fixed size. Growth does not copy elements, and
// removal releases blocks that are no longer necessary.
type pages[T any] struct {
	blocks []*[pageSize]T
	length int
}

// at returns the element at i. The pointer is valid until the list shrinks.
func (p *pages[T]) at(i uint32) *T { return &p.blocks[i/pageSize][i%pageSize] }

func (p *pages[T]) push(value T) {
	if p.length == len(p.blocks)*pageSize {
		p.blocks = append(p.blocks, new([pageSize]T))
	}
	p.length++
	*p.at(uint32(p.length - 1)) = value
}

// pop removes the last element. It keeps one spare block, so that changes
// around a block boundary do not allocate each time.
func (p *pages[T]) pop() {
	var zero T
	*p.at(uint32(p.length - 1)) = zero
	p.length--
	if last := len(p.blocks) - 1; p.length <= (last-1)*pageSize {
		p.blocks[last] = nil
		p.blocks = p.blocks[:last]
	}
}

func (p *pages[T]) estimatedBytes() int64 {
	return memsize.Slice(p.blocks) + int64(len(p.blocks))*memsize.Alloc(int(unsafe.Sizeof([pageSize]T{})))
}
