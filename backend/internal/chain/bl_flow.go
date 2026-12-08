package chain

import (
	"encoding/json"
	"math"
	"strings"
)

func IsBLFlowMethod(m string) bool {
	switch m {
	case "ProposeBLTransfer", "AcceptBLTransfer", "RejectBLTransfer", "WithdrawBLTransfer", "RequestBLSurrender", "ApproveBLSurrender", "RejectBLSurrender", "WithdrawBLSurrender":
		return true
	}
	return false
}
func AllowedBLFlowMethod(role, m string) bool {
	switch m {
	case "ProposeBLTransfer", "WithdrawBLTransfer":
		return role == "exporter" || role == "bank"
	case "AcceptBLTransfer", "RejectBLTransfer":
		return role == "bank" || role == "importer"
	case "RequestBLSurrender", "WithdrawBLSurrender":
		return role == "importer"
	case "ApproveBLSurrender", "RejectBLSurrender":
		return role == "carrier"
	}
	return false
}

type flowRequest struct {
	BL        string `json:"bl_id"`
	Transfer  string `json:"transfer_id"`
	Surrender string `json:"surrender_id"`
	To        string `json:"to_holder_id"`
	Reason    string `json:"reason"`
	Rev       int64  `json:"expected_revision"`
	AppRev    int64  `json:"expected_application_revision"`
}

func flowStatus(m string) (string, int64) {
	switch m {
	case "ProposeBLTransfer", "RequestBLSurrender":
		return "PENDING", 1
	case "AcceptBLTransfer":
		return "ACCEPTED", 2
	case "ApproveBLSurrender":
		return "APPROVED", 2
	case "RejectBLTransfer", "RejectBLSurrender":
		return "REJECTED", 2
	case "WithdrawBLTransfer", "WithdrawBLSurrender":
		return "WITHDRAWN", 2
	}
	return "", 0
}
func flowResult(c Command, tx string, raw []byte) (BLResult, error) {
	var r BLResult
	var p flowRequest
	if json.Unmarshal(raw, &r) != nil || json.Unmarshal(c.Payload, &p) != nil || !IsBLFlowMethod(c.Method) || r.OrderID != c.BusinessID || r.RequestID != c.RequestID || r.TxID != tx || r.BLID != p.BL || !validID(r.BLID) || p.Rev < 1 || p.Rev == math.MaxInt64 || r.Revision != p.Rev+1 || r.ContractVersion < 1 || r.OrderRevision < 1 || r.Version < 1 || r.LCVersion < 1 || !validID(r.LCID) || !validID(r.DocumentID) || r.ConfirmationStatus != "ACCEPTED" || r.AmendmentID != "" || r.AmendmentStatus != "" || r.AmendmentRevision != 0 {
		return r, ErrUnconfirmed
	}
	status, rev := flowStatus(c.Method)
	if rev == 2 && p.AppRev != 1 {
		return r, ErrUnconfirmed
	}
	if strings.Contains(c.Method, "BLTransfer") {
		if !validID(p.Transfer) || r.TransferID != p.Transfer || r.TransferStatus != status || r.TransferRevision != rev || r.SurrenderID != "" || r.SurrenderStatus != "" || r.SurrenderRevision != 0 || r.TransferCount < 0 || r.TransferCount > 2 || c.Method == "AcceptBLTransfer" && r.TransferCount == 0 || c.Method != "AcceptBLTransfer" && r.TransferCount == 2 || r.Status != "ISSUED" || !validID(r.HolderID) {
			return r, ErrUnconfirmed
		}
	} else {
		if !validID(p.Surrender) || r.SurrenderID != p.Surrender || r.SurrenderStatus != status || r.SurrenderRevision != rev || r.TransferID != "" || r.TransferStatus != "" || r.TransferRevision != 0 || r.TransferCount != 2 {
			return r, ErrUnconfirmed
		}
		if c.Method == "ApproveBLSurrender" {
			if r.Status != "SURRENDERED" || r.HolderID != "" {
				return r, ErrUnconfirmed
			}
		} else if r.Status != "ISSUED" || !validID(r.HolderID) {
			return r, ErrUnconfirmed
		}
	}
	return r, nil
}

type BLFlowApplication struct {
	TransferID     string `json:"transfer_id"`
	SurrenderID    string `json:"surrender_id"`
	BLID           string `json:"bl_id"`
	OrderID        string `json:"order_id"`
	Version        int64  `json:"bl_version"`
	Hash           string `json:"bl_version_hash"`
	No             int64  `json:"transfer_no"`
	From           string `json:"from_holder_id"`
	To             string `json:"to_holder_id"`
	Kind           string `json:"transfer_type"`
	Holder         string `json:"holder_id"`
	Carrier        string `json:"carrier_id"`
	SettlementID   string `json:"settlement_id"`
	SettlementHash string `json:"settlement_hash"`
	Status         string `json:"status"`
	Revision       int64  `json:"revision"`
	AppliedAt      int64  `json:"applied_at"`
	ApplyReason    string `json:"apply_reason"`
	Reviewer       string `json:"reviewer_id"`
	ReviewedAt     int64  `json:"reviewed_at"`
	ReviewReason   string `json:"review_reason"`
	WithdrawnAt    int64  `json:"withdrawn_at"`
	WithdrawReason string `json:"withdraw_reason"`
}

func verifyFlowApplication(query func(string, any) (json.RawMessage, error), c Command, r BLResult, h BLEvent, v BLVersion, actor, role string) error {
	var p flowRequest
	if json.Unmarshal(c.Payload, &p) != nil {
		return ErrUnconfirmed
	}
	status, rev := flowStatus(c.Method)
	if h.OldStatus != "ISSUED" || h.OldConfirmation != "ACCEPTED" || h.OldVersion != r.Version || h.OldDataHash != v.DataHash || h.DataHash != v.DataHash || h.TransferID != r.TransferID || h.SurrenderID != r.SurrenderID || h.ApplicationStatus != status || h.Reason != p.Reason || rev == 1 && h.OldApplicationStatus != "" || rev == 2 && h.OldApplicationStatus != "PENDING" {
		return ErrUnconfirmed
	}
	method := "GetBLSurrender"
	if r.TransferID != "" {
		method = "GetBLTransfer"
	}
	raw, e := query(method, BLQuery{OrderID: r.OrderID, BLID: r.BLID, TransferID: r.TransferID, SurrenderID: r.SurrenderID})
	var a BLFlowApplication
	if e != nil || json.Unmarshal(raw, &a) != nil || a.OrderID != r.OrderID || a.BLID != r.BLID || a.Version != v.Version || a.Hash != v.DataHash || a.TransferID != r.TransferID || a.SurrenderID != r.SurrenderID || a.Revision < rev || a.Revision > 2 || a.AppliedAt <= 0 || a.AppliedAt > h.At || rev == 2 && (a.Status != status || a.Revision != 2) || rev == 1 && a.Revision == 1 && a.Status != "PENDING" {
		return ErrUnconfirmed
	}
	if rev == 1 {
		if a.AppliedAt != h.At || a.ApplyReason != p.Reason {
			return ErrUnconfirmed
		}
	} else if strings.HasPrefix(c.Method, "Withdraw") {
		if a.WithdrawnAt != h.At || a.WithdrawReason != p.Reason {
			return ErrUnconfirmed
		}
	} else if a.Reviewer != actor || a.ReviewedAt != h.At || a.ReviewReason != p.Reason {
		return ErrUnconfirmed
	}
	if r.TransferID != "" {
		if !validID(a.From) || !validID(a.To) || a.From == a.To || h.OldHolder != a.From || rev == 1 && a.To != p.To {
			return ErrUnconfirmed
		}
		switch a.No {
		case 1:
			if a.Kind != "EXPORTER_TO_BANK" || a.SettlementID != "" || a.SettlementHash != "" {
				return ErrUnconfirmed
			}
		case 2:
			if a.Kind != "BANK_TO_IMPORTER" || !validID(a.SettlementID) || !txPattern.MatchString(a.SettlementHash) {
				return ErrUnconfirmed
			}
		default:
			return ErrUnconfirmed
		}
		from, to := "exporter", "bank"
		if a.No == 2 {
			from, to = "bank", "importer"
		}
		if rev == 1 || c.Method == "WithdrawBLTransfer" {
			if actor != a.From || role != from {
				return ErrUnconfirmed
			}
		} else if actor != a.To || role != to {
			return ErrUnconfirmed
		}
		if c.Method == "AcceptBLTransfer" {
			if r.HolderID != a.To || r.TransferCount != a.No {
				return ErrUnconfirmed
			}
		} else if r.HolderID != a.From || r.TransferCount != a.No-1 {
			return ErrUnconfirmed
		}
	} else {
		if !validID(a.Holder) || !validID(a.Carrier) || h.OldHolder != a.Holder {
			return ErrUnconfirmed
		}
		if rev == 1 || c.Method == "WithdrawBLSurrender" {
			if actor != a.Holder || role != "importer" {
				return ErrUnconfirmed
			}
		} else if actor != a.Carrier || role != "carrier" {
			return ErrUnconfirmed
		}
		if c.Method != "ApproveBLSurrender" && r.HolderID != a.Holder {
			return ErrUnconfirmed
		}
	}
	return nil
}
