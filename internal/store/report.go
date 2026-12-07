package store

import "context"

// SkipNoAccess marks a skip made because the rater couldn't open the MR on GitLab.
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

func (s *Store) Report(ctx context.Context, datasetID string) (Report, error) {
	r := Report{Raters: []RaterProgress{}, MRs: []MRProgress{}}
	rows, err := s.db.QueryContext(ctx, s.q(`SELECT i.project_id, i.mr_iid, i.merge_sha,
		(SELECT COUNT(*) FROM labels l WHERE l.dataset_id = i.dataset_id AND l.project_id = i.project_id AND l.mr_iid = i.mr_iid),
		(SELECT COUNT(*) FROM skips k WHERE k.dataset_id = i.dataset_id AND k.project_id = i.project_id AND k.mr_iid = i.mr_iid),
		(SELECT COUNT(*) FROM skips k WHERE k.dataset_id = i.dataset_id AND k.project_id = i.project_id AND k.mr_iid = i.mr_iid AND k.reason = ?)
		FROM items i WHERE i.dataset_id = ?
		ORDER BY i.seq, i.project_id, i.mr_iid`), SkipNoAccess, datasetID)
	if err != nil {
		return r, err
	}
	for rows.Next() {
		var m MRProgress
		if err := rows.Scan(&m.ProjectID, &m.MRIID, &m.MergeSHA, &m.Labels, &m.Skips, &m.NoAccess); err != nil {
			rows.Close()
			return r, err
		}
		r.MRs = append(r.MRs, m)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return r, err
	}
	r.Items = len(r.MRs)

	rows, err = s.db.QueryContext(ctx, s.q(`SELECT rater_id, SUM(labeled), SUM(skipped) FROM (
		SELECT rater_id, 1 AS labeled, 0 AS skipped FROM labels WHERE dataset_id = ?
		UNION ALL
		SELECT rater_id, 0, 1 FROM skips WHERE dataset_id = ?
	) AS answers GROUP BY rater_id ORDER BY rater_id`), datasetID, datasetID)
	if err != nil {
		return r, err
	}
	defer rows.Close()
	for rows.Next() {
		var p RaterProgress
		if err := rows.Scan(&p.RaterID, &p.Labeled, &p.Skipped); err != nil {
			return r, err
		}
		r.Raters = append(r.Raters, p)
	}
	return r, rows.Err()
}
