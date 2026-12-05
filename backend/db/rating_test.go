package db

import (
	"auction/model"
	"context"
	"testing"
	"time"
)

func ratingOf(t *testing.T, q *Queries, uid int64) int {
	t.Helper()
	u, err := q.GetUserByID(context.Background(), uid)
	if err != nil {
		t.Fatal(err)
	}
	return u.Rating
}

func TestDealConfirmGivesRating(t *testing.T) {
	q, ctx := testQueries(t), context.Background()
	s := model.DefaultSettings()
	seller, buyer, stranger := newUser(t, q, 9001), newUser(t, q, 9001), newUser(t, q, 9001)
	if seller.Rating != model.DefaultRatingStart {
		t.Fatalf("стартовый рейтинг: %d", seller.Rating)
	}
	lot := newFinishedLot(t, q, seller.ID, "-1 second", map[int64]int{buyer.ID: 500})
	if _, err := q.MarkFinished(ctx, lot); err != nil {
		t.Fatal(err)
	}
	if _, _, err := q.ConfirmDeal(ctx, stranger.ID, lot, s); err != ErrNotFound {
		t.Fatalf("чужая сделка: %v", err)
	}
	st, out, err := q.ConfirmDeal(ctx, seller.ID, lot, s)
	if err != nil || !st.MyConfirmed || st.PeerConfirmed || st.Status != model.DealPending || st.AutoConfirmAt == nil {
		t.Fatalf("продавец подтвердил: %+v, %v", st, err)
	}
	if len(out.Notes) != 1 || out.Notes[0].UserID != buyer.ID || out.Notes[0].Type != model.NoteDealConfirmed {
		t.Errorf("победителю — просьба подтвердить: %+v", out.Notes)
	}
	if _, _, err := q.ConfirmDeal(ctx, seller.ID, lot, s); apiCode(err) != "already_confirmed" {
		t.Fatalf("повторное подтверждение: %v", err)
	}
	st, _, err = q.ConfirmDeal(ctx, buyer.ID, lot, s)
	if err != nil || st.Status != model.DealCompleted {
		t.Fatalf("победитель подтвердил: %+v, %v", st, err)
	}
	for _, u := range []int64{seller.ID, buyer.ID} {
		if r := ratingOf(t, q, u); r != model.DefaultRatingStart+s.RatingDealReward {
			t.Errorf("рейтинг %d после сделки: %d", u, r)
		}
	}
	info, err := q.RatingInfo(ctx, buyer.ID, s, 10, 0)
	if err != nil || info.Total != 1 || info.History[0].Kind != model.RatingDealCompleted || info.History[0].LotID == nil {
		t.Fatalf("история: %+v, %v", info, err)
	}
	stats, err := q.GetUserStats(ctx, seller.ID)
	if err != nil || stats.Deals != 1 || stats.Rating != info.Rating {
		t.Fatalf("статистика: %+v, %v", stats, err)
	}
}

func TestRatingAutoFreezeAndTerm(t *testing.T) {
	q, ctx := testQueries(t), context.Background()
	s := model.DefaultSettings()
	admin, u := newUser(t, q, 9001), newUser(t, q, 9001)
	if _, err := q.db.ExecContext(ctx, `UPDATE users SET role = 'admin' WHERE id = $1`, admin.ID); err != nil {
		t.Fatal(err)
	}
	// списание, после которого рейтинг остаётся не ниже порога, не замораживает
	if _, err := q.AdjustRating(ctx, admin.ID, u.ID, -s.RatingStart, "проверка", s); err != nil {
		t.Fatal(err)
	}
	if got, _ := q.GetUserByID(ctx, u.ID); got.Frozen || got.Rating != 0 {
		t.Fatalf("рейтинг 0 при пороге 0 — ещё не заморозка: %+v", got)
	}
	out, err := q.AdjustRating(ctx, admin.ID, u.ID, -1, "ещё одно нарушение", s)
	if err != nil {
		t.Fatal(err)
	}
	frozenNote := false
	for _, n := range out.Notes {
		frozenNote = frozenNote || n.Type == model.NoteAccountFrozen
	}
	got, _ := q.GetUserByID(ctx, u.ID)
	if !got.Frozen || got.FrozenUntil != nil || !frozenNote {
		t.Fatalf("автозаморозка: %+v, уведомления %+v", got, out.Notes)
	}
	// замороженный не делает ставок и не создаёт лотов
	lot := newFinishedLot(t, q, admin.ID, "1 hour", nil)
	if _, err := q.PlaceBid(ctx, lot, u.ID, 100); apiCode(err) != "account_frozen" {
		t.Fatalf("ставка замороженного: %v", err)
	}
	if list, _, err := q.ListUsers(ctx, model.UserFilter{Frozen: "auto", Q: u.Username}, 10, 0); err != nil || len(list) != 1 || !list[0].FrozenAuto {
		t.Fatalf("фильтр «заморожены автоматически»: %+v, %v", list, err)
	}

	// администратор назначает срок; когда он выходит, заморозка снимается сама
	if _, err := q.SetFreezeTerm(ctx, admin.ID, u.ID, time.Now().Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	if got, _ := q.GetUserByID(ctx, u.ID); got.FrozenUntil == nil {
		t.Fatalf("срок не сохранился: %+v", got)
	}
	if _, err := q.db.ExecContext(ctx, `UPDATE users SET frozen_until = now() - interval '1 second' WHERE id = $1`, u.ID); err != nil {
		t.Fatal(err)
	}
	if got, _ := q.GetUserByID(ctx, u.ID); got.Frozen {
		t.Fatalf("срок вышел — заморозка уже не действует, даже до фоновой задачи")
	}
	out, err = q.UnfreezeExpired(ctx)
	if err != nil {
		t.Fatal(err)
	}
	unfrozen := false
	for _, n := range out.Notes {
		unfrozen = unfrozen || (n.UserID == u.ID && n.Type == model.NoteAccountUnfrozen)
	}
	if !unfrozen {
		t.Fatalf("уведомление о снятии: %+v", out.Notes)
	}
	if _, err := q.PlaceBid(ctx, lot, u.ID, 100); err != nil {
		t.Fatalf("после разморозки ставка проходит: %v", err)
	}
}
