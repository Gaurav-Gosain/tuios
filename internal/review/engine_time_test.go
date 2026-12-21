package review

import "time"

func testTime() time.Time { return time.Now().Add(-time.Hour) }
