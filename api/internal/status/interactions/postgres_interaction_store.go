package statusinteractions

import (
	"context"
	"encoding/json"
	"sort"

	statusmodel "billboard-backent/api/internal/status/model"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
)

type PostgresInteractionStore struct {
	pool *pgxpool.Pool
}

func NewPostgresInteractionStore(pool *pgxpool.Pool) *PostgresInteractionStore {
	return &PostgresInteractionStore{pool: pool}
}

func (s *PostgresInteractionStore) EnsureSchema(ctx context.Context) error {
	_, err := s.pool.Exec(ctx, `
		CREATE TABLE IF NOT EXISTS status_poll_votes (
			status_id    UUID NOT NULL REFERENCES statuses(id) ON DELETE CASCADE,
			sticker_id   TEXT NOT NULL,
			voter_id     UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
			option_index INT NOT NULL CHECK (option_index >= 0 AND option_index < 12),
			created_at   TIMESTAMPTZ NOT NULL DEFAULT NOW(),
			updated_at   TIMESTAMPTZ NOT NULL DEFAULT NOW(),
			PRIMARY KEY (status_id, sticker_id, voter_id)
		);
		CREATE INDEX IF NOT EXISTS idx_status_poll_votes_lookup
			ON status_poll_votes (status_id, sticker_id, option_index);

		CREATE TABLE IF NOT EXISTS status_question_answers (
			id         UUID PRIMARY KEY DEFAULT gen_random_uuid(),
			status_id  UUID NOT NULL REFERENCES statuses(id) ON DELETE CASCADE,
			sticker_id TEXT NOT NULL,
			author_id  UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
			prompt     TEXT NOT NULL DEFAULT '',
			answer     TEXT NOT NULL,
			created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
		);
		CREATE INDEX IF NOT EXISTS idx_status_question_answers_lookup
			ON status_question_answers (status_id, sticker_id, author_id, created_at DESC);

		CREATE TABLE IF NOT EXISTS bell_poll_votes (
			bell_id      TEXT NOT NULL,
			poll_id      TEXT NOT NULL,
			voter_id     UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
			option_index INT NOT NULL CHECK (option_index >= 0 AND option_index < 12),
			created_at   TIMESTAMPTZ NOT NULL DEFAULT NOW(),
			PRIMARY KEY (bell_id, poll_id, voter_id, option_index)
		);
		CREATE INDEX IF NOT EXISTS idx_bell_poll_votes_bell
			ON bell_poll_votes (bell_id, poll_id);
	`)
	return err
}

func (s *PostgresInteractionStore) CastPollVote(
	ctx context.Context,
	statusID, stickerID, voterID string,
	optionIndex, optionCount int,
) (PollVoteResult, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return PollVoteResult{}, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	if _, err := tx.Exec(ctx, `
		INSERT INTO status_poll_votes (status_id, sticker_id, voter_id, option_index)
		VALUES ($1, $2, $3, $4)
		ON CONFLICT (status_id, sticker_id, voter_id)
		DO UPDATE SET option_index = EXCLUDED.option_index, updated_at = NOW()`,
		statusID, stickerID, voterID, optionIndex,
	); err != nil {
		return PollVoteResult{}, err
	}

	rows, err := tx.Query(ctx, `
		SELECT option_index, COUNT(*)::int
		FROM status_poll_votes
		WHERE status_id = $1 AND sticker_id = $2
		GROUP BY option_index`,
		statusID, stickerID,
	)
	if err != nil {
		return PollVoteResult{}, err
	}
	size := max(optionCount, optionIndex+1)
	byIdx := map[int]int{}
	for rows.Next() {
		var idx, cnt int
		if scanErr := rows.Scan(&idx, &cnt); scanErr == nil {
			byIdx[idx] = cnt
			if idx+1 > size {
				size = idx + 1
			}
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return PollVoteResult{}, err
	}

	if err := tx.Commit(ctx); err != nil {
		return PollVoteResult{}, err
	}
	counts := make([]int, size)
	for idx, cnt := range byIdx {
		if idx >= 0 && idx < len(counts) {
			counts[idx] = cnt
		}
	}
	return PollVoteResult{
		StatusID:      statusID,
		StickerID:     stickerID,
		SelectedIndex: optionIndex,
		Counts:        counts,
	}, nil
}

func (s *PostgresInteractionStore) SaveQuestionAnswer(
	ctx context.Context,
	statusID, stickerID, authorID, prompt, answer string,
) (QuestionAnswerRecord, error) {
	var rec QuestionAnswerRecord
	err := s.pool.QueryRow(ctx, `
		WITH ins AS (
			INSERT INTO status_question_answers (status_id, sticker_id, author_id, prompt, answer)
			VALUES ($1, $2, $3, $4, $5)
			RETURNING id::text, status_id::text, sticker_id, author_id::text, prompt, answer, created_at
		)
		SELECT ins.id, ins.status_id, ins.sticker_id, ins.author_id,
		       COALESCE(u.username, ''), COALESCE(u.display_name, ''), COALESCE(u.avatar_url, ''),
		       ins.prompt, ins.answer, ins.created_at
		FROM ins
		JOIN users u ON u.id = ins.author_id::uuid`,
		statusID, stickerID, authorID, prompt, answer,
	).Scan(
		&rec.ID, &rec.StatusID, &rec.StickerID, &rec.AuthorID,
		&rec.AuthorUsername, &rec.AuthorName, &rec.AuthorAvatar,
		&rec.Prompt, &rec.Answer, &rec.CreatedAt,
	)
	return rec, err
}

func (s *PostgresInteractionStore) ListQuestionAnswers(
	ctx context.Context,
	statusID, stickerID, viewerID string,
	isOwner bool,
	limit, offset int,
) ([]QuestionAnswerRecord, error) {
	if _, err := uuid.Parse(statusID); err != nil {
		return []QuestionAnswerRecord{}, nil
	}
	rows, err := s.pool.Query(ctx, `
		SELECT a.id::text, a.status_id::text, a.sticker_id, a.author_id::text,
		       COALESCE(u.username, ''), COALESCE(u.display_name, ''), COALESCE(u.avatar_url, ''),
		       a.prompt, a.answer, a.created_at
		FROM status_question_answers a
		JOIN users u ON u.id = a.author_id
		WHERE a.status_id = $1 AND a.sticker_id = $2
		  AND ($3 OR a.author_id = $4)
		ORDER BY a.created_at DESC
		LIMIT $5 OFFSET $6`,
		statusID, stickerID, isOwner, viewerID, limit, offset,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]QuestionAnswerRecord, 0)
	for rows.Next() {
		var r QuestionAnswerRecord
		if err := rows.Scan(
			&r.ID, &r.StatusID, &r.StickerID, &r.AuthorID,
			&r.AuthorUsername, &r.AuthorName, &r.AuthorAvatar,
			&r.Prompt, &r.Answer, &r.CreatedAt,
		); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func (s *PostgresInteractionStore) HydrateStatusMetas(
	ctx context.Context,
	viewerID string,
	statuses []*statusmodel.Status,
) error {
	ids := make([]string, 0, len(statuses))
	seen := map[string]bool{}
	for _, st := range statuses {
		if st == nil || st.ID == "" || seen[st.ID] {
			continue
		}
		if _, err := uuid.Parse(st.ID); err != nil {
			continue
		}
		seen[st.ID] = true
		ids = append(ids, st.ID)
	}
	if len(ids) == 0 {
		return nil
	}

	pollCountsByStatus := map[string]map[string]map[int]int{}
	pollMineByStatus := map[string]map[string]int{}
	answersMineByStatus := map[string]map[string]string{}

	vRows, err := s.pool.Query(ctx, `
		SELECT status_id::text, sticker_id, option_index, COUNT(*)::int
		FROM status_poll_votes
		WHERE status_id = ANY($1::uuid[])
		GROUP BY status_id, sticker_id, option_index`, ids,
	)
	if err != nil {
		return err
	}
	for vRows.Next() {
		var stID, stickerID string
		var optIdx, cnt int
		if scanErr := vRows.Scan(&stID, &stickerID, &optIdx, &cnt); scanErr == nil {
			if pollCountsByStatus[stID] == nil {
				pollCountsByStatus[stID] = map[string]map[int]int{}
			}
			if pollCountsByStatus[stID][stickerID] == nil {
				pollCountsByStatus[stID][stickerID] = map[int]int{}
			}
			pollCountsByStatus[stID][stickerID][optIdx] = cnt
		}
	}
	vRows.Close()

	if _, parseErr := uuid.Parse(viewerID); parseErr == nil {
		mRows, err := s.pool.Query(ctx, `
			SELECT status_id::text, sticker_id, option_index
			FROM status_poll_votes
			WHERE status_id = ANY($1::uuid[]) AND voter_id = $2`, ids, viewerID,
		)
		if err != nil {
			return err
		}
		for mRows.Next() {
			var stID, stickerID string
			var optIdx int
			if scanErr := mRows.Scan(&stID, &stickerID, &optIdx); scanErr == nil {
				if pollMineByStatus[stID] == nil {
					pollMineByStatus[stID] = map[string]int{}
				}
				pollMineByStatus[stID][stickerID] = optIdx
			}
		}
		mRows.Close()

		aRows, err := s.pool.Query(ctx, `
			SELECT DISTINCT ON (status_id, sticker_id)
			       status_id::text, sticker_id, answer
			FROM status_question_answers
			WHERE status_id = ANY($1::uuid[]) AND author_id = $2
			ORDER BY status_id, sticker_id, created_at DESC`, ids, viewerID,
		)
		if err != nil {
			return err
		}
		for aRows.Next() {
			var stID, stickerID, ans string
			if scanErr := aRows.Scan(&stID, &stickerID, &ans); scanErr == nil {
				if answersMineByStatus[stID] == nil {
					answersMineByStatus[stID] = map[string]string{}
				}
				answersMineByStatus[stID][stickerID] = ans
			}
		}
		aRows.Close()
	}

	for _, st := range statuses {
		if st == nil || len(st.MetaJSON) == 0 {
			continue
		}
		pc := pollCountsByStatus[st.ID]
		pm := pollMineByStatus[st.ID]
		am := answersMineByStatus[st.ID]
		if len(pc) > 0 || len(pm) > 0 || len(am) > 0 {
			st.MetaJSON = json.RawMessage(HydrateMetaWithMaps(st.MetaJSON, pc, pm, am))
		}
	}
	return nil
}

func (s *PostgresInteractionStore) ToggleBellPollVote(
	ctx context.Context,
	bellID, pollID, voterID string,
	optionIndex int,
	allowMulti bool,
) (BellPollTally, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return BellPollTally{}, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var exists bool
	if err := tx.QueryRow(ctx, `
		SELECT EXISTS(
			SELECT 1 FROM bell_poll_votes
			WHERE bell_id = $1 AND poll_id = $2 AND voter_id = $3 AND option_index = $4
		)`, bellID, pollID, voterID, optionIndex,
	).Scan(&exists); err != nil {
		return BellPollTally{}, err
	}

	if allowMulti {
		if exists {
			_, err = tx.Exec(ctx, `
				DELETE FROM bell_poll_votes
				WHERE bell_id = $1 AND poll_id = $2 AND voter_id = $3 AND option_index = $4`,
				bellID, pollID, voterID, optionIndex,
			)
		} else {
			_, err = tx.Exec(ctx, `
				INSERT INTO bell_poll_votes (bell_id, poll_id, voter_id, option_index)
				VALUES ($1, $2, $3, $4) ON CONFLICT DO NOTHING`,
				bellID, pollID, voterID, optionIndex,
			)
		}
		if err != nil {
			return BellPollTally{}, err
		}
	} else {
		if _, err = tx.Exec(ctx, `
			DELETE FROM bell_poll_votes
			WHERE bell_id = $1 AND poll_id = $2 AND voter_id = $3`,
			bellID, pollID, voterID,
		); err != nil {
			return BellPollTally{}, err
		}
		if !exists {
			if _, err = tx.Exec(ctx, `
				INSERT INTO bell_poll_votes (bell_id, poll_id, voter_id, option_index)
				VALUES ($1, $2, $3, $4) ON CONFLICT DO NOTHING`,
				bellID, pollID, voterID, optionIndex,
			); err != nil {
				return BellPollTally{}, err
			}
		}
	}

	if err := tx.Commit(ctx); err != nil {
		return BellPollTally{}, err
	}
	byBell, err := s.ListBellPollTallies(ctx, voterID, []string{bellID})
	if err != nil {
		return BellPollTally{}, err
	}
	for _, t := range byBell[bellID] {
		if t.PollID == pollID {
			return t, nil
		}
	}
	return BellPollTally{PollID: pollID, Counts: []int{}, SelectedIndices: []int{}}, nil
}

func (s *PostgresInteractionStore) ListBellPollTallies(
	ctx context.Context,
	viewerID string,
	bellIDs []string,
) (map[string][]BellPollTally, error) {
	out := map[string][]BellPollTally{}
	if len(bellIDs) == 0 {
		return out, nil
	}
	rows, err := s.pool.Query(ctx, `
		SELECT bell_id, poll_id, option_index,
		       COUNT(*)::int,
		       BOOL_OR(voter_id::text = $2) AS is_mine
		FROM bell_poll_votes
		WHERE bell_id = ANY($1::text[])
		GROUP BY bell_id, poll_id, option_index`,
		bellIDs, viewerID,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	type pollAccum struct {
		maxIdx   int
		counts   map[int]int
		selected map[int]bool
	}
	accums := map[string]map[string]*pollAccum{}
	for rows.Next() {
		var bID, pID string
		var optIdx, cnt int
		var isMine bool
		if scanErr := rows.Scan(&bID, &pID, &optIdx, &cnt, &isMine); scanErr == nil {
			if accums[bID] == nil {
				accums[bID] = map[string]*pollAccum{}
			}
			a := accums[bID][pID]
			if a == nil {
				a = &pollAccum{counts: map[int]int{}, selected: map[int]bool{}}
				accums[bID][pID] = a
			}
			a.counts[optIdx] = cnt
			if optIdx+1 > a.maxIdx {
				a.maxIdx = optIdx + 1
			}
			if isMine {
				a.selected[optIdx] = true
			}
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	for bID, polls := range accums {
		for pID, a := range polls {
			counts := make([]int, a.maxIdx)
			for idx, cnt := range a.counts {
				if idx >= 0 && idx < len(counts) {
					counts[idx] = cnt
				}
			}
			selected := make([]int, 0, len(a.selected))
			for idx := range a.selected {
				selected = append(selected, idx)
			}
			sort.Ints(selected)
			out[bID] = append(out[bID], BellPollTally{
				PollID:          pID,
				Counts:          counts,
				SelectedIndices: selected,
			})
		}
	}
	return out, nil
}
