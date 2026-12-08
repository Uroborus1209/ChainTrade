package main

func customsMethod(m string) bool {
	switch m {
	case "CreateCustomsApplication", "UpdateCustomsApplicationDraft", "SubmitCustomsApplication", "WithdrawCustomsApplication", "ApproveCustomsApplication", "RejectCustomsApplication":
		return true
	}
	return false
}

func validCustomsReplay(m string, r *TradeOperationResult) bool {
	if r == nil || validateID(r.EntityID) != nil || validateID(r.ApplicationID) != nil || r.ContractVersion < 1 || validatePDFHash(r.ApplicationDataHash) != nil || r.ApplicationRevision < 1 || r.EventID != "" || r.EventDataHash != "" || r.ReleaseID != "" || r.DeliveryID != "" || r.BLStatus != "" || r.BLRevision != 0 || r.ShipmentRevision != 0 || r.ShipmentStatus != "" {
		return false
	}
	if !customsMethod(m) || r.EntityType != "CUSTOMS" || r.ReportID != "" || r.ReportDataHash != "" || r.BLID != "" || r.ShipmentID != "" || r.Version != r.Revision {
		return false
	}
	if r.Version == 0 {
		if r.DocumentID != "" || r.Status != "" || r.EntityDataHash != "" {
			return false
		}
	} else if r.Version < 1 || validateID(r.DocumentID) != nil || r.Status != CustomsApproved || validatePDFHash(r.EntityDataHash) != nil {
		return false
	}
	switch m {
	case "CreateCustomsApplication":
		return r.ApplicationRevision == 1 && r.ApplicationStatus == TradeApplicationDraft
	case "UpdateCustomsApplicationDraft":
		return r.ApplicationRevision >= 2 && r.ApplicationStatus == TradeApplicationDraft
	case "SubmitCustomsApplication":
		return r.ApplicationRevision >= 2 && r.ApplicationStatus == TradeApplicationPending
	case "WithdrawCustomsApplication":
		return r.ApplicationRevision >= 2 && r.ApplicationStatus == TradeApplicationWithdrawn
	case "RejectCustomsApplication":
		return r.ApplicationRevision >= 3 && r.ApplicationStatus == TradeApplicationRejected
	case "ApproveCustomsApplication":
		return r.ApplicationRevision >= 3 && r.ApplicationStatus == TradeApplicationApproved && r.Version >= 1
	}
	return false
}
