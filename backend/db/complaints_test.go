package db

import (
	"auction/model"
	"context"
	"testing"
)

func TestComplaintFlow(t *testing.T) {
	q, ctx := testQueries(t), context.Background()
	s := model.DefaultSettings()
	admin, seller, winner, loser, stranger := newUser(t, q, 9001), newUser(t, q, 9001), newUser(t, q, 9001), newUser(t, q, 9001), newUser(t, q, 9001)
	if _, err := q.db.ExecContext(ctx, `UPDATE users SET role = 'admin' WHERE id = $1`, admin.ID); err != nil {
		t.Fatal(err)
	}

	// до окончания торгов жаловаться нельзя
	active := newFinishedLot(t, q, seller.ID, "1 hour", map[int64]int{winner.ID: 500})
	desc := "Не отвечает в чате уже неделю"
	if _, err := q.CreateComplaint(ctx, seller.ID, NewComplaint{Category: model.CategoryAuction, LotID: active, TargetID: winner.ID, Type: model.ComplaintNoContact, Description: desc}); apiCode(err) != "lot_not_finished" {
		t.Fatalf("жалоба до окончания: %v", err)
	}

	lot := newFinishedLot(t, q, seller.ID, "-1 second", map[int64]int{winner.ID: 500, loser.ID: 400})
	if _, err := q.MarkFinished(ctx, lot); err != nil {
		t.Fatal(err)
	}
	// посторонний не участник; «не вышел на связь» — только между продавцом и победителем
	if _, err := q.CreateComplaint(ctx, stranger.ID, NewComplaint{Category: model.CategoryAuction, LotID: lot, TargetID: seller.ID, Type: model.ComplaintOther, Description: desc}); apiCode(err) != "not_participant" {
		t.Fatalf("посторонний: %v", err)
	}
	if _, err := q.CreateComplaint(ctx, loser.ID, NewComplaint{Category: model.CategoryAuction, LotID: lot, TargetID: seller.ID, Type: model.ComplaintNoContact, Description: desc}); apiCode(err) != "validation" {
		t.Fatalf("проигравший — «не вышел на связь»: %v", err)
	}
	// переписка сторон прикладывается копией
	d, err := q.OpenChatDialog(ctx, seller.ID, winner.ID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := q.SendChatMessage(ctx, seller.ID, d.ID, "Когда заберёте?"); err != nil {
		t.Fatal(err)
	}
	c, err := q.CreateComplaint(ctx, seller.ID, NewComplaint{
		Category: model.CategoryAuction, LotID: lot, TargetID: winner.ID, Type: model.ComplaintNoContact, Description: desc, AttachChat: true,
	})
	if err != nil || c.Status != model.ComplaintOpen || len(c.Messages) < 2 { // системное об итогах + вопрос продавца
		t.Fatalf("жалоба: %+v, %v", c, err)
	}
	if _, err := q.CreateComplaint(ctx, seller.ID, NewComplaint{Category: model.CategoryAuction, LotID: lot, TargetID: loser.ID, Type: model.ComplaintOther, Description: desc}); apiCode(err) != "already_complained" {
		t.Fatalf("вторая жалоба по тому же лоту: %v", err)
	}
	// тот, на кого пожаловались, видит жалобу без доказательств; посторонний — не видит
	if got, err := q.GetComplaint(ctx, winner.ID, c.ID, false); err != nil || got.Description != "" || got.Messages != nil {
		t.Fatalf("глазами нарушителя: %+v, %v", got, err)
	}
	if _, err := q.GetComplaint(ctx, stranger.ID, c.ID, false); err != ErrNotFound {
		t.Fatalf("посторонний видит жалобу: %v", err)
	}

	// решение: сделка сорвана, рейтинг списан, обе стороны уведомлены, заморозка на 7 дней
	res, err := q.ResolveComplaint(ctx, admin.ID, c.ID, ComplaintDecision{
		Accept: true, Comment: "Подтверждено перепиской", Penalty: true, Sanction: model.SanctionFreeze,
	}, s)
	if err != nil {
		t.Fatal(err)
	}
	if res.Complaint.Status != model.ComplaintAccepted || res.Complaint.RatingDelta == nil || *res.Complaint.RatingDelta != -s.RatingDealPenalty {
		t.Fatalf("итог: %+v", res.Complaint)
	}
	if r := ratingOf(t, q, winner.ID); r != model.DefaultRatingStart-s.RatingDealPenalty {
		t.Errorf("рейтинг нарушителя: %d", r)
	}
	if got, _ := q.GetUserByID(ctx, winner.ID); !got.Frozen {
		t.Errorf("санкция «заморозка» не применилась")
	}
	results := map[int64]bool{}
	for _, n := range res.Out.Notes {
		if n.Type == model.NoteComplaintResult {
			results[n.UserID] = true
		}
	}
	if !results[seller.ID] || !results[winner.ID] {
		t.Errorf("уведомления сторонам: %+v", res.Out.Notes)
	}
	var status string
	if err := q.db.QueryRowContext(ctx, `SELECT status FROM deals WHERE lot_id = $1`, lot).Scan(&status); err != nil || status != model.DealFailed {
		t.Errorf("сделка: %q, %v", status, err)
	}
	if _, err := q.ResolveComplaint(ctx, admin.ID, c.ID, ComplaintDecision{Comment: "ещё раз"}, s); apiCode(err) != "already_resolved" {
		t.Fatalf("повторное решение: %v", err)
	}
	if stats, _ := q.GetUserStats(ctx, winner.ID); stats.Complaints != 1 {
		t.Errorf("подтверждённых жалоб: %d", stats.Complaints)
	}
}
