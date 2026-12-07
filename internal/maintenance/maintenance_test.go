package maintenance

import (
	"sync"
	"testing"
)

func TestWorkExcludesMaintenanceUntilAllUsersFinish(t *testing.T) {
	var c Coordinator
	a, _ := c.Work()
	b, _ := c.Work()
	a()
	a()
	if _, err := c.Start("delete"); err != ErrBusy {
		t.Fatal(err)
	}
	b()
	finish, err := c.Start("restart")
	if err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	for i := 0; i < 32; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if release, e := c.Work(); e == nil {
				release()
				t.Error("work entered maintenance")
			}
		}()
	}
	wg.Wait()
	if _, err := c.Start("update"); err != ErrBusy {
		t.Fatal(err)
	}
	finish()
	finish()
	release, err := c.Work()
	if err != nil || c.Busy() {
		t.Fatal(err)
	}
	release()
}
