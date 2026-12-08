package main

import "reflect"

// 校验信用证申请历史操作类型
func validLCApplicationHistoryAction(h *LCApplicationHistory) bool {
	if h == nil || validateReason(h.Reason, false) != nil {
		return false
	}
	if h.Action == "CreateLCApplication" {
		return h.Revision == 1 && h.OperatorRole == RoleImporter && h.OldStatus == "" && h.OldData == nil && h.NewStatus == LCApplicationStatusDraft
	}
	if h.Revision <= 1 || h.OldData == nil {
		return false
	}
	if h.OldData.Amount != h.NewData.Amount || h.OldData.Currency != h.NewData.Currency {
		return false
	}
	if h.Action != "UpdateLCApplicationDraft" && !reflect.DeepEqual(*h.OldData, h.NewData) {
		return false
	}
	switch h.Action {
	case "UpdateLCApplicationDraft":
		return h.OperatorRole == RoleImporter && h.OldStatus == LCApplicationStatusDraft && h.NewStatus == LCApplicationStatusDraft && !reflect.DeepEqual(*h.OldData, h.NewData)
	case "SubmitLCApplication":
		return h.OperatorRole == RoleImporter && h.OldStatus == LCApplicationStatusDraft && h.NewStatus == LCApplicationStatusPending
	case "WithdrawLCApplication":
		return h.OperatorRole == RoleImporter && (h.OldStatus == LCApplicationStatusDraft || h.OldStatus == LCApplicationStatusPending) && h.NewStatus == LCApplicationStatusWithdrawn && validateReason(h.Reason, true) == nil
	case "ApproveLCApplication":
		return h.OperatorRole == RoleBank && h.OldStatus == LCApplicationStatusPending && h.NewStatus == LCApplicationStatusApproved
	case "RejectLCApplication":
		return h.OperatorRole == RoleBank && h.OldStatus == LCApplicationStatusPending && h.NewStatus == LCApplicationStatusRejected && validateReason(h.Reason, true) == nil
	}
	return false
}

func validLCHistoryAction(h *LCHistory) bool {
	if h == nil || validateReason(h.Reason, false) != nil {
		return false
	}
	if h.Action == OperationOpenLC {
		return h.Revision == 1 && h.OperatorRole == RoleBank && h.OldVersion == 0 && h.NewVersion == 1 && h.OldStatus == "" && h.NewStatus == LCStatusIssued && h.OldDataHash == "" && h.AmendmentID == ""
	}
	if h.Revision <= 1 || h.OldVersion < 1 {
		return false
	}
	if h.Action == "AcceptLCAmendment" {
		if h.NewVersion <= h.OldVersion || h.NewVersion-h.OldVersion != 1 {
			return false
		}
	} else if h.NewVersion != h.OldVersion || h.NewDataHash != h.OldDataHash {
		return false
	}
	switch h.Action {
	case "AcceptLC":
		return h.AmendmentID == "" && h.OperatorRole == RoleExporter && (h.OldStatus == LCBeneficiaryStatusPending || h.OldStatus == LCBeneficiaryStatusObjected) && h.NewStatus == LCBeneficiaryStatusAccepted
	case "ObjectLC":
		return h.AmendmentID == "" && h.OperatorRole == RoleExporter && h.OldStatus == LCBeneficiaryStatusPending && h.NewStatus == LCBeneficiaryStatusObjected && validateReason(h.Reason, true) == nil
	}
	if validateID(h.AmendmentID) != nil {
		return false
	}
	switch h.Action {
	case "ProposeLCAmendment":
		return h.OperatorRole == RoleImporter && h.OldStatus == "" && h.NewStatus == LCAmendmentStatusPendingBank && validateReason(h.Reason, true) == nil
	case "ApproveLCAmendment":
		return h.OperatorRole == RoleBank && h.OldStatus == LCAmendmentStatusPendingBank && h.NewStatus == LCAmendmentStatusPendingBeneficiary
	case "RejectLCAmendment":
		return h.OperatorRole == RoleBank && h.OldStatus == LCAmendmentStatusPendingBank && h.NewStatus == LCAmendmentStatusBankRejected && validateReason(h.Reason, true) == nil
	case "AcceptLCAmendment":
		return h.OperatorRole == RoleExporter && h.OldStatus == LCAmendmentStatusPendingBeneficiary && h.NewStatus == LCAmendmentStatusAccepted
	case "RejectLCAmendmentByBeneficiary":
		return h.OperatorRole == RoleExporter && h.OldStatus == LCAmendmentStatusPendingBeneficiary && h.NewStatus == LCAmendmentStatusBeneficiaryRejected && validateReason(h.Reason, true) == nil
	}
	return false
}

// 校验信用证历史与变更申请的一致性
func lcHistoryMatchesAmendment(h *LCHistory, a *LCAmendment) bool {
	if h == nil || a == nil || h.AmendmentID != a.AmendmentID || h.OldVersion != a.BaseVersion {
		return false
	}
	switch h.Action {
	case "ProposeLCAmendment":
		return h.Timestamp == a.AppliedAt && h.Reason == a.ApplyReason && h.OperatorID == a.ApplicantID
	case "ApproveLCAmendment":
		return (a.Status == LCAmendmentStatusPendingBeneficiary || a.Status == LCAmendmentStatusAccepted || a.Status == LCAmendmentStatusBeneficiaryRejected) && h.Timestamp == a.BankReviewedAt && h.Reason == a.BankReason && h.OperatorID == a.BankReviewerID
	case "RejectLCAmendment":
		return a.Status == LCAmendmentStatusBankRejected && h.Timestamp == a.BankReviewedAt && h.Reason == a.BankReason && h.OperatorID == a.BankReviewerID
	case "AcceptLCAmendment":
		return a.Status == LCAmendmentStatusAccepted && h.NewVersion == a.NewVersion && h.Timestamp == a.BeneficiaryAt && h.Reason == a.BeneficiaryReason && h.OperatorID == a.BeneficiaryID
	case "RejectLCAmendmentByBeneficiary":
		return a.Status == LCAmendmentStatusBeneficiaryRejected && h.Timestamp == a.BeneficiaryAt && h.Reason == a.BeneficiaryReason && h.OperatorID == a.BeneficiaryID
	}
	return false
}
