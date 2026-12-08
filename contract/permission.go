package main

import (
	"errors"
	"strings"

	"chainmaker.org/chainmaker/contract-sdk-go/v2/sdk"
)

// ==================== 可信调用者信息 ====================

type SenderInfo struct {
	Address string
	OrgID   string
}

// getSenderInfo 从 SDK 获取真实交易调用者信息
func getSenderInfo() (*SenderInfo, error) {
	address, err := sdk.Instance.GetSenderAddr()
	if err != nil || strings.TrimSpace(address) == "" {
		return nil, errors.New(ErrPermissionDenied)
	}

	orgID, err := sdk.Instance.GetSenderOrgId()
	if err != nil || strings.TrimSpace(orgID) == "" {
		return nil, errors.New(ErrPermissionDenied)
	}

	return &SenderInfo{
		Address: address,
		OrgID:   orgID,
	}, nil
}

// ==================== 角色与组织映射 ====================

func isKnownOrganization(orgID string) bool {
	switch orgID {
	case OrgExporter, OrgImporter, OrgCarrier, OrgBank:
		return true

	default:
		return false
	}
}

func validateRoleOrganization(role, orgID string) error {
	if !isKnownOrganization(orgID) {
		return errors.New(ErrPermissionDenied)
	}

	switch role {

	case RoleExporter:
		if orgID != OrgExporter {
			return errors.New(ErrPermissionDenied)
		}

	case RoleImporter:
		if orgID != OrgImporter {
			return errors.New(ErrPermissionDenied)
		}

	case RoleCarrier:
		if orgID != OrgCarrier {
			return errors.New(ErrPermissionDenied)
		}

	case RoleBank:
		if orgID != OrgBank {
			return errors.New(ErrPermissionDenied)
		}

	case RoleCustoms, RoleInspector, RoleAdmin, RoleAuditor:

	default:
		return errors.New(ErrPermissionDenied)
	}

	return nil
}

// ==================== 身份授权读取 ====================

func loadIdentityByAddress(address string) (*Identity, error) {
	var identity Identity

	exists, err := readJSONState(
		KeyAuthIdentity,
		address,
		&identity,
	)
	if err != nil {
		return nil, err
	}

	if !exists {
		return nil, errors.New(ErrIdentityNotFound)
	}

	if identity.Address != address {
		return nil, errors.New(ErrStateCorrupted)
	}

	if err := validateID(identity.IdentityID); err != nil {
		return nil, errors.New(ErrStateCorrupted)
	}
	indexedAddress, indexed, err := readState(KeyAuthIdxIdentityID, identity.IdentityID)
	if err != nil {
		return nil, err
	}
	if !indexed || string(indexedAddress) != address {
		return nil, errors.New(ErrStateCorrupted)
	}

	return &identity, nil
}

func loadIdentityByID(identityID string) (*Identity, error) {
	if err := validateID(identityID); err != nil {
		return nil, err
	}

	data, exists, err := readState(
		KeyAuthIdxIdentityID,
		identityID,
	)
	if err != nil {
		return nil, err
	}

	if !exists {
		return nil, errors.New(ErrIdentityNotFound)
	}

	identity, err := loadIdentityByAddress(string(data))
	if err != nil {
		return nil, err
	}

	if identity.IdentityID != identityID {
		return nil, errors.New(ErrStateCorrupted)
	}

	return identity, nil
}

// ==================== 身份有效性校验 ====================

func validateActiveIdentity(identity *Identity) error {
	if !identity.Enabled {
		return errors.New(ErrIdentityDisabled)
	}

	return validateRoleOrganization(
		identity.Role,
		identity.OrgID,
	)
}

// getCallerIdentity 获取当前调用者的有效业务身份
func getCallerIdentity() (*Identity, error) {
	sender, err := getSenderInfo()
	if err != nil {
		return nil, err
	}

	identity, err := loadIdentityByAddress(sender.Address)
	if err != nil {
		return nil, err
	}

	// 授权记录中的组织必须与真实交易组织一致
	if identity.OrgID != sender.OrgID {
		return nil, errors.New(ErrPermissionDenied)
	}

	if err := validateActiveIdentity(identity); err != nil {
		return nil, err
	}

	return identity, nil
}

// ==================== 角色权限 ====================

func requireRole(identity *Identity, allowed ...string) error {
	if err := validateActiveIdentity(identity); err != nil {
		return err
	}

	for _, role := range allowed {
		if identity.Role == role {
			return nil
		}
	}

	return errors.New(ErrPermissionDenied)
}

// ==================== 订单参与者校验 ====================

func requireOrderExporter(identity *Identity, order *TradeOrder) error {
	if err := requireRole(identity, RoleExporter); err != nil {
		return err
	}

	if identity.IdentityID != order.ExporterID {
		return errors.New(ErrPermissionDenied)
	}

	return nil
}

func requireOrderImporter(identity *Identity, order *TradeOrder) error {
	if err := requireRole(identity, RoleImporter); err != nil {
		return err
	}

	if identity.IdentityID != order.ImporterID {
		return errors.New(ErrPermissionDenied)
	}

	return nil
}

func requireOrderCarrier(identity *Identity, order *TradeOrder) error {
	if err := requireRole(identity, RoleCarrier); err != nil {
		return err
	}

	if identity.IdentityID != order.CarrierID {
		return errors.New(ErrPermissionDenied)
	}

	return nil
}

func requireOrderBank(identity *Identity, order *TradeOrder) error {
	if err := requireRole(identity, RoleBank); err != nil {
		return err
	}

	if identity.IdentityID != order.BankID {
		return errors.New(ErrPermissionDenied)
	}

	return nil
}

// ==================== 订单读取权限 ====================

func requireOrderReadPermission(identity *Identity, order *TradeOrder) error {
	if err := validateActiveIdentity(identity); err != nil {
		return err
	}

	if order.Status == OrderStatusCancelled {
		confirmedCancellation, err := isConfirmedCancellation(order)
		if err != nil {
			return err
		}
		if !confirmedCancellation {
			return requireOrderExporter(identity, order)
		}
	}

	switch identity.Role {

	case RoleExporter:
		return requireOrderExporter(identity, order)

	case RoleImporter:
		if order.Status == OrderStatusDraft {
			return errors.New(ErrPermissionDenied)
		}
		return requireOrderImporter(identity, order)

	case RoleCarrier:
		if order.Status == OrderStatusDraft ||
			order.Status == OrderStatusSubmitted ||
			order.Status == OrderStatusPendingConfirmation {
			return errors.New(ErrPermissionDenied)
		}
		return requireOrderCarrier(identity, order)

	case RoleBank:
		if order.Status == OrderStatusDraft ||
			order.Status == OrderStatusSubmitted ||
			order.Status == OrderStatusPendingConfirmation {
			return errors.New(ErrPermissionDenied)
		}
		return requireOrderBank(identity, order)

	default:
		return errors.New(ErrPermissionDenied)
	}
}

// ==================== 创建订单参与者校验 ====================

func requireIdentityRoleByID(identityID, role string) (*Identity, error) {
	identity, err := loadIdentityByID(identityID)
	if err != nil {
		return nil, err
	}

	if err := requireRole(identity, role); err != nil {
		return nil, err
	}

	return identity, nil
}

func validateOrderParticipants(req CreateTradeOrderRequest) error {
	if _, err := requireIdentityRoleByID(
		req.ImporterID,
		RoleImporter,
	); err != nil {
		return err
	}

	if _, err := requireIdentityRoleByID(
		req.CarrierID,
		RoleCarrier,
	); err != nil {
		return err
	}

	if _, err := requireIdentityRoleByID(
		req.BankID,
		RoleBank,
	); err != nil {
		return err
	}

	return nil
}

// ==================== 内部身份授权写入 ====================

// createIdentity 仅供可信初始化及授权管理方法调用。
// 不得直接暴露为公开业务接口。
func createIdentity(identity *Identity) error {
	if err := validateID(identity.IdentityID); err != nil {
		return err
	}

	if err := validateText(identity.Address, 256, true); err != nil {
		return err
	}

	if err := validateText(identity.Name, MaxTextLength, true); err != nil {
		return err
	}

	if err := validateRoleOrganization(
		identity.Role,
		identity.OrgID,
	); err != nil {
		return err
	}

	addressExists, err := stateExists(
		KeyAuthIdentity,
		identity.Address,
	)
	if err != nil {
		return err
	}

	if addressExists {
		return errors.New(ErrIdentityAlreadyExists)
	}

	idExists, err := stateExists(
		KeyAuthIdxIdentityID,
		identity.IdentityID,
	)
	if err != nil {
		return err
	}

	if idExists {
		return errors.New(ErrIdentityAlreadyExists)
	}

	if err := writeJSONState(
		KeyAuthIdentity,
		identity.Address,
		identity,
	); err != nil {
		return err
	}

	return writeState(
		KeyAuthIdxIdentityID,
		identity.IdentityID,
		[]byte(identity.Address),
	)
}
