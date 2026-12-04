package scripthost

import (
	"errors"
	"testing"

	"github.com/dop251/goja"
)

func TestTimeoutFromHostCall(t *testing.T) {
	vm := goja.New()
	_ = vm.Set("boom", func() { panic(vm.NewGoError(errTimeout)) })
	_, err := vm.RunString("boom()")
	if got := reasonOf(err); got != ReasonTimeout {
		t.Fatalf("reason = %q, want %q", got, ReasonTimeout)
	}
	if got := describe(err); !errors.Is(got, errTimeout) || got.Error() != errTimeout.Error() {
		t.Fatalf("describe = %v", got)
	}
}
