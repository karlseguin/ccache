package ccache

import (
	"testing"
	"time"

	"github.com/karlseguin/ccache/v3/assert"
)

func Test_Bucket_GetMissFromBucket(t *testing.T) {
	bucket := testBucket()
	assert.Nil(t, bucket.get("invalid"))
}

func Test_Bucket_GetHitFromBucket(t *testing.T) {
	bucket := testBucket()
	item := bucket.get("power")
	assertValue(t, item, "9000")
}

func Test_Bucket_DeleteItemFromBucket(t *testing.T) {
	bucket := testBucket()
	bucket.deleteItem(bucket.get("power"))
	assert.Nil(t, bucket.get("power"))
}

func Test_Bucket_SetsANewBucketItem(t *testing.T) {
	bucket := testBucket()
	item, existing := bucket.set("spice", "flow", time.Minute, false)
	assertValue(t, item, "flow")
	item = bucket.get("spice")
	assertValue(t, item, "flow")
	assert.Equal(t, existing, nil)
}

func Test_Bucket_SetsAnExistingItem(t *testing.T) {
	bucket := testBucket()
	item, existing := bucket.set("power", "9001", time.Minute, false)
	assertValue(t, item, "9001")
	item = bucket.get("power")
	assertValue(t, item, "9001")
	assertValue(t, existing, "9000")
}

func testBucket() *bucket[string] {
	b := &bucket[string]{lookup: make(map[string]*Item[string])}
	b.lookup["power"] = &Item[string]{
		key:   "power",
		value: "9000",
	}
	return b
}

func assertValue(t *testing.T, item *Item[string], expected string) {
	assert.Equal(t, item.value, expected)
}

func Test_Bucket_DeleteFuncDoesNotDeleteReplacement(t *testing.T) {
	bucket := testBucket()
	deletables := make(chan *Item[string], 1)
	replaced := make(chan struct{})

	count := bucket.deleteFunc(func(key string, item *Item[string]) bool {
		// Queue a replacement for the matched key while deleteFunc still
		// holds the read lock. The replacement lands before deleteFunc
		// takes the write lock to remove its matches.
		go func() {
			defer close(replaced)
			bucket.set(key, "9001", time.Minute, false)
		}()
		time.Sleep(100 * time.Millisecond)
		return true
	}, deletables)
	<-replaced

	assert.Equal(t, count, 0)
	assertValue(t, bucket.get("power"), "9001")
	assert.Equal(t, len(deletables), 0)
}
