package store

import "context"

// SkipNoAccess marks a skip made because the rater couldn't open the MR on the forge.
const SkipNoAccess = "no_access"

// Report is how far labeling has got, for a dataset's owner: counts per MR
// and per rater, never what anyone answered.
type Report struct {
	Items  int
	Raters []RaterProgress
	MRs    []MRProgress
}

type RaterProgress struct {
	RaterID int64
	Labeled int
	Skipped int
}

type MRProgress struct {
	ProjectID int64
	MRIID     int64
	MergeSHA  string
	Labels    int
	Skips     int
	NoAccess  int // skips because the rater couldn't open the MR
}

func (f *ForgeStore) Report(ctx context.Context, datasetID string) (Report, error) {
	r := Report{Raters: []RaterProgress{}, MRs: []MRProgress{}}
	err := f.read(ctx, func(db querier) error {
		// key is NULL for a skip, so COUNT(key) counts labels.
		mrs, err := db.QueryContext(ctx, f.q(`SELECT i.project_id, i.mr_iid, i.merge_sha,
			COUNT(a.key), COUNT(a.rater_id) - COUNT(a.key), COUNT(CASE WHEN a.skip_reason = ? THEN 1 END)
			FROM items i LEFT JOIN answers a ON `+answersToItem+`
			WHERE i.forge_id = ? AND i.dataset_id = ?
			GROUP BY i.seq, i.project_id, i.mr_iid, i.merge_sha
			ORDER BY i.seq, i.project_id, i.mr_iid`), SkipNoAccess, f.id, datasetID)
		if err != nil {
			return err
		}
		defer mrs.Close()
		for mrs.Next() {
			var m MRProgress
			if err := mrs.Scan(&m.ProjectID, &m.MRIID, &m.MergeSHA, &m.Labels, &m.Skips, &m.NoAccess); err != nil {
				return err
			}
			r.MRs = append(r.MRs, m)
		}
		if err := mrs.Err(); err != nil {
			return err
		}
		mrs.Close()
		r.Items = len(r.MRs)

		raters, err := db.QueryContext(ctx, f.q(`SELECT rater_id, COUNT(key), COUNT(*) - COUNT(key) FROM answers
			WHERE forge_id = ? AND dataset_id = ? GROUP BY rater_id ORDER BY rater_id`), f.id, datasetID)
		if err != nil {
			return err
		}
		defer raters.Close()
		for raters.Next() {
			var p RaterProgress
			if err := raters.Scan(&p.RaterID, &p.Labeled, &p.Skipped); err != nil {
				return err
			}
			r.Raters = append(r.Raters, p)
		}
		return raters.Err()
	})
	return r, err
}
