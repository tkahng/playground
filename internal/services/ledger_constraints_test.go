package services

import (
	"context"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tkahng/playground/internal/database"
	"github.com/tkahng/playground/internal/models"
	"github.com/tkahng/playground/internal/stores"
	"github.com/tkahng/playground/internal/testdb"
)

func TestLedgerService_PostTransfer_RejectsOverdraft(t *testing.T) {
	t.Parallel()
	testdb.WithTx(t, func(ctx context.Context, db database.Dbx) {
		adapter := stores.NewDbAdapterDecorators(db)
		ledger := NewDbLedgerService(adapter)
		userID := uuid.New()

		mustFundWallet(t, ctx, adapter, ledger, userID, 100)

		wallet, err := ledger.GetOrCreateUserWallet(ctx, userID)
		if err != nil {
			t.Fatalf("GetOrCreateUserWallet: %v", err)
		}
		issuance, err := ledger.GetSystemAccount(ctx, models.SystemAccountPointsIssuance)
		if err != nil {
			t.Fatalf("GetSystemAccount: %v", err)
		}

		// Attempt to debit 101 from a wallet that only has 100.
		_, err = ledger.PostTransfer(ctx, PostTransferInput{
			LedgerCode:      "POINTS",
			DebitAccountID:  wallet.ID,
			CreditAccountID: issuance.ID,
			Amount:          101,
			TransferCode:    models.TransferCodePurchase,
		})
		if err == nil {
			t.Fatal("PostTransfer overdraft: want error, got nil")
		}
		if !strings.Contains(err.Error(), "insufficient balance") {
			t.Errorf("PostTransfer overdraft error = %q, want to contain \"insufficient balance\"", err.Error())
		}
	})
}

func TestLedgerService_CreatePendingTransfer_RejectsWhenAvailableBalanceInsufficient(t *testing.T) {
	t.Parallel()
	testdb.WithTx(t, func(ctx context.Context, db database.Dbx) {
		adapter := stores.NewDbAdapterDecorators(db)
		ledger := NewDbLedgerService(adapter)
		userID := uuid.New()

		mustFundWallet(t, ctx, adapter, ledger, userID, 100)

		wallet, err := ledger.GetOrCreateUserWallet(ctx, userID)
		if err != nil {
			t.Fatalf("GetOrCreateUserWallet: %v", err)
		}
		escrow, err := ledger.GetSystemAccount(ctx, models.SystemAccountGameEscrow)
		if err != nil {
			t.Fatalf("GetSystemAccount: %v", err)
		}

		// Place an 80-point pending hold.
		_, err = ledger.CreatePendingTransfer(ctx, PostTransferInput{
			LedgerCode:      "POINTS",
			DebitAccountID:  wallet.ID,
			CreditAccountID: escrow.ID,
			Amount:          80,
			TransferCode:    models.TransferCodeBetEscrow,
		})
		if err != nil {
			t.Fatalf("CreatePendingTransfer 80: %v", err)
		}

		// Available is now 20. Attempt a 30-point pending hold.
		_, err = ledger.CreatePendingTransfer(ctx, PostTransferInput{
			LedgerCode:      "POINTS",
			DebitAccountID:  wallet.ID,
			CreditAccountID: escrow.ID,
			Amount:          30,
			TransferCode:    models.TransferCodeBetEscrow,
		})
		if err == nil {
			t.Fatal("CreatePendingTransfer over available balance: want error, got nil")
		}
		if !strings.Contains(err.Error(), "insufficient available balance") {
			t.Errorf("error = %q, want to contain \"insufficient available balance\"", err.Error())
		}
	})
}

func TestLedgerService_PostTransfer_RejectsZeroAmount(t *testing.T) {
	t.Parallel()
	testdb.WithTx(t, func(ctx context.Context, db database.Dbx) {
		adapter := stores.NewDbAdapterDecorators(db)
		ledger := NewDbLedgerService(adapter)

		issuance, err := ledger.GetSystemAccount(ctx, models.SystemAccountPointsIssuance)
		if err != nil {
			t.Fatalf("GetSystemAccount: %v", err)
		}
		wallet, err := ledger.GetOrCreateUserWallet(ctx, uuid.New())
		if err != nil {
			t.Fatalf("GetOrCreateUserWallet: %v", err)
		}

		_, err = ledger.PostTransfer(ctx, PostTransferInput{
			LedgerCode:      "POINTS",
			DebitAccountID:  issuance.ID,
			CreditAccountID: wallet.ID,
			Amount:          0,
			TransferCode:    models.TransferCodePurchase,
		})
		if err == nil {
			t.Fatal("PostTransfer amount=0: want error, got nil")
		}
		if !strings.Contains(err.Error(), "must be positive") {
			t.Errorf("error = %q, want to contain \"must be positive\"", err.Error())
		}
	})
}

func TestLedgerService_PostTransfer_RejectsNegativeAmount(t *testing.T) {
	t.Parallel()
	testdb.WithTx(t, func(ctx context.Context, db database.Dbx) {
		adapter := stores.NewDbAdapterDecorators(db)
		ledger := NewDbLedgerService(adapter)

		issuance, err := ledger.GetSystemAccount(ctx, models.SystemAccountPointsIssuance)
		if err != nil {
			t.Fatalf("GetSystemAccount: %v", err)
		}
		wallet, err := ledger.GetOrCreateUserWallet(ctx, uuid.New())
		if err != nil {
			t.Fatalf("GetOrCreateUserWallet: %v", err)
		}

		_, err = ledger.PostTransfer(ctx, PostTransferInput{
			LedgerCode:      "POINTS",
			DebitAccountID:  issuance.ID,
			CreditAccountID: wallet.ID,
			Amount:          -1,
			TransferCode:    models.TransferCodePurchase,
		})
		if err == nil {
			t.Fatal("PostTransfer amount=-1: want error, got nil")
		}
		if !strings.Contains(err.Error(), "must be positive") {
			t.Errorf("error = %q, want to contain \"must be positive\"", err.Error())
		}
	})
}

func TestLedgerService_CreatePendingTransfer_RejectsZeroAmount(t *testing.T) {
	t.Parallel()
	testdb.WithTx(t, func(ctx context.Context, db database.Dbx) {
		adapter := stores.NewDbAdapterDecorators(db)
		ledger := NewDbLedgerService(adapter)

		userID := uuid.New()
		mustFundWallet(t, ctx, adapter, ledger, userID, 100)
		wallet, err := ledger.GetOrCreateUserWallet(ctx, userID)
		if err != nil {
			t.Fatalf("GetOrCreateUserWallet: %v", err)
		}
		escrow, err := ledger.GetSystemAccount(ctx, models.SystemAccountGameEscrow)
		if err != nil {
			t.Fatalf("GetSystemAccount: %v", err)
		}

		_, err = ledger.CreatePendingTransfer(ctx, PostTransferInput{
			LedgerCode:      "POINTS",
			DebitAccountID:  wallet.ID,
			CreditAccountID: escrow.ID,
			Amount:          0,
			TransferCode:    models.TransferCodeBetEscrow,
		})
		if err == nil {
			t.Fatal("CreatePendingTransfer amount=0: want error, got nil")
		}
		if !strings.Contains(err.Error(), "must be positive") {
			t.Errorf("error = %q, want to contain \"must be positive\"", err.Error())
		}
	})
}

// TestLedgerService_DbConstraint_RejectsOverdraft verifies the DB-level CHECK constraint
// on ledger.accounts fires when a direct balance update would overdraft a wallet account,
// bypassing the application-layer checkDebitConstraint.
func TestLedgerService_DbConstraint_RejectsOverdraft(t *testing.T) {
	t.Parallel()
	testdb.WithTx(t, func(ctx context.Context, db database.Dbx) {
		adapter := stores.NewDbAdapterDecorators(db)
		ledger := NewDbLedgerService(adapter)
		userID := uuid.New()

		mustFundWallet(t, ctx, adapter, ledger, userID, 100)

		wallet, err := ledger.GetOrCreateUserWallet(ctx, userID)
		if err != nil {
			t.Fatalf("GetOrCreateUserWallet: %v", err)
		}

		// Directly increment debits_posted by 101 — bypassing app-layer guard.
		// The DB CHECK constraint must reject this.
		_, err = adapter.Ledger().AtomicUpdateAccountBalances(ctx, wallet.ID, 101, 0, 0, 0)
		if err == nil {
			t.Fatal("AtomicUpdateAccountBalances overdraft: want DB constraint error, got nil")
		}
	})
}

// The issuance account never takes back more points than it issued, or the ledger would say that
// fewer than zero points exist. Issuing points is always allowed.
func TestLedgerService_IssuanceAccount_TakesBackOnlyWhatItIssued(t *testing.T) {
	t.Parallel()
	testdb.WithTx(t, func(ctx context.Context, db database.Dbx) {
		// The escrow account has no limit of its own, so only the issuance account can refuse.
		adapter := stores.NewDbAdapterDecorators(db)
		ledger := NewDbLedgerService(adapter)
		issuance, err := ledger.GetSystemAccount(ctx, models.SystemAccountPointsIssuance)
		require.NoError(t, err)
		escrow, err := ledger.GetSystemAccount(ctx, models.SystemAccountGameEscrow)
		require.NoError(t, err)

		// giveBack is a transfer of points from escrow to the issuance account.
		giveBack := func(amount int64) PostTransferInput {
			return PostTransferInput{
				DebitAccountID:  escrow.ID,
				CreditAccountID: issuance.ID,
				Amount:          amount,
				TransferCode:    models.TransferCodeBetWin,
			}
		}

		// The account has issued nothing yet, and can issue 100 points.
		mustFundWallet(t, ctx, adapter, ledger, uuid.New(), 100)

		// It takes back a part of them, at once or as a hold.
		_, err = ledger.PostTransfer(ctx, giveBack(60))
		require.NoError(t, err)
		hold, err := ledger.CreatePendingTransfer(ctx, giveBack(30))
		require.NoError(t, err)

		// 10 points are left, because the hold counts too. Neither kind of transfer can take 11.
		_, err = ledger.PostTransfer(ctx, giveBack(11))
		assert.ErrorContains(t, err, "exceeds what the account issued")
		_, err = ledger.CreatePendingTransfer(ctx, giveBack(11))
		assert.ErrorContains(t, err, "exceeds what the account issued")

		// The last 10 are accepted, and so is the hold: everything that was issued is back.
		_, err = ledger.PostTransfer(ctx, giveBack(10))
		require.NoError(t, err)
		_, err = ledger.PostPendingTransfer(ctx, hold.ID)
		require.NoError(t, err)
		issuance, err = ledger.GetSystemAccount(ctx, models.SystemAccountPointsIssuance)
		require.NoError(t, err)
		assert.Zero(t, issuance.Balance())
	})
}
