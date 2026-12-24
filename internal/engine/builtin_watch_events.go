package engine

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"sort"
	"strconv"
	"time"

	"github.com/corrupt952/tbdsh/internal/table"
)

type watchRow struct {
	key       string
	signature string
	values    map[string]interface{}
}

type watchEvent struct {
	name   string
	values map[string]interface{}
}

type watchDiffer func(rows []watchRow) []watchEvent

func (req watchRequest) differ() watchDiffer {
	switch {
	case !req.diffEvents:
		return func(rows []watchRow) []watchEvent { return eventsForAll("", rows) }
	case req.keyColumn != "":
		return keyedDiffer()
	default:
		return signatureDiffer()
	}
}

func eventsForAll(name string, rows []watchRow) []watchEvent {
	events := make([]watchEvent, len(rows))
	for i, row := range rows {
		events[i] = watchEvent{name: name, values: row.values}
	}
	return events
}

func keyedDiffer() watchDiffer {
	var prev map[string]watchRow
	return func(rows []watchRow) []watchEvent {
		cur := make(map[string]watchRow, len(rows))
		var order []string
		occurrences := make(map[string]int, len(rows))
		for _, row := range rows {
			key := row.key + "\x00" + strconv.Itoa(occurrences[row.key])
			occurrences[row.key]++
			order = append(order, key)
			cur[key] = row
		}
		var events []watchEvent
		for _, key := range order {
			old, existed := prev[key]
			switch {
			case prev == nil:
				events = append(events, watchEvent{name: "init", values: cur[key].values})
			case !existed:
				events = append(events, watchEvent{name: "added", values: cur[key].values})
			case old.signature != cur[key].signature:
				events = append(events, watchEvent{name: "changed", values: cur[key].values})
			}
		}
		var removed []string
		for key := range prev {
			if _, still := cur[key]; !still {
				removed = append(removed, key)
			}
		}
		sort.Strings(removed)
		for _, key := range removed {
			events = append(events, watchEvent{name: "removed", values: prev[key].values})
		}
		prev = cur
		return events
	}
}

func signatureDiffer() watchDiffer {
	var prev map[string][]watchRow
	return func(rows []watchRow) []watchEvent {
		cur := make(map[string][]watchRow, len(rows))
		var events []watchEvent
		for _, row := range rows {
			cur[row.signature] = append(cur[row.signature], row)
			if prev == nil {
				events = append(events, watchEvent{name: "init", values: row.values})
			}
		}
		if prev != nil {
			events = signatureChanges(prev, cur, rows)
		}
		prev = cur
		return events
	}
}

func signatureChanges(prev, cur map[string][]watchRow, rows []watchRow) []watchEvent {
	var events []watchEvent
	added := make(map[string]int)
	for _, row := range rows {
		if added[row.signature] < len(cur[row.signature])-len(prev[row.signature]) {
			added[row.signature]++
			events = append(events, watchEvent{name: "added", values: row.values})
		}
	}
	var shrunk []string
	for signature := range prev {
		if len(prev[signature]) > len(cur[signature]) {
			shrunk = append(shrunk, signature)
		}
	}
	sort.Strings(shrunk)
	for _, signature := range shrunk {
		gone := prev[signature][len(cur[signature]):]
		events = append(events, eventsForAll("removed", gone)...)
	}
	return events
}

func (s *Session) streamWatchEvents(ctx context.Context, req watchRequest, stdout, stderr io.Writer) int {
	diff := req.differ()
	warnedKey := false
	out := bufio.NewWriter(stdout)
	return req.schedule.run(ctx, func(frame int) (int, bool) {
		var body, errOut bytes.Buffer
		res := s.runWatched(ctx, req.pipeline, &body, &errOut)
		if res.err != nil {
			if ctx.Err() == nil {
				fmt.Fprintf(stderr, "watch: %v\n", res.err)
			}
			return 0, true
		}
		if s.isLeaving() {
			return 0, false
		}
		if errOut.Len() > 0 && ctx.Err() == nil {
			_, _ = stderr.Write(errOut.Bytes())
		}

		var rows []watchRow
		if res.hasUnprintedTable() {
			rows = req.tableRows(res.table)
			if req.diffEvents && req.keyColumn != "" && len(res.table.Cols) > 0 && res.table.FindCol(req.keyColumn) < 0 && !warnedKey {
				fmt.Fprintf(stderr, "watch: --key column %q not found; falling back to row signature\n", req.keyColumn)
				warnedKey = true
			}
		} else {
			rows = lineRows(body.String())
		}

		stamp := time.Now().Format(time.RFC3339)
		for _, event := range diff(rows) {
			if err := event.write(out, frame, stamp); err != nil {
				return 0, false
			}
		}
		return 0, out.Flush() == nil
	})
}

func (req watchRequest) tableRows(tbl *table.Table) []watchRow {
	keyIndex := tbl.FindCol(req.keyColumn)
	rows := make([]watchRow, tbl.RowCount())
	for r := range rows {
		values := rowValues(tbl, r)
		row := watchRow{values: values}
		if req.diffEvents {
			row.signature = watchSignature(values)
		}
		row.key = row.signature
		if keyIndex >= 0 {
			row.key = tbl.Cols[keyIndex].CellRawString(r)
		}
		rows[r] = row
	}
	return rows
}

func lineRows(text string) []watchRow {
	lines := splitLinesKeepNoTrailingEmpty(text)
	rows := make([]watchRow, len(lines))
	for i, line := range lines {
		rows[i] = watchRow{key: line, signature: line, values: map[string]interface{}{"line": line}}
	}
	return rows
}

func watchSignature(values map[string]interface{}) string {
	encoded, err := json.Marshal(values)
	if err != nil {
		return fmt.Sprintf("err:%v", err)
	}
	return string(encoded)
}

func (e watchEvent) write(w io.Writer, frame int, stamp string) error {
	record := make(map[string]interface{}, len(e.values)+3)
	for name, value := range e.values {
		record[name] = value
	}
	record["_frame"] = frame
	record["_ts"] = stamp
	if e.name != "" {
		record["_event"] = e.name
	}
	return json.NewEncoder(w).Encode(record)
}
