package main

import (
	"encoding/json"
	"errors"
	"strconv"
	"strings"

	"chainmaker.org/chainmaker/contract-sdk-go/v2/pb/protogo"
	"chainmaker.org/chainmaker/contract-sdk-go/v2/sdk"
)

const (
	adminIdentityID       = "ADMIN-001"
	adminInitializedField = "admin_initialized"

	nativeAdminRole = "ADMIN"
)

// CallerInfo 当前交易调用者信息
type CallerInfo struct {
	Address    string   `json:"address"`
	OrgID      string   `json:"org_id"`
	NativeRole string   `json:"native_role"`
	Registered bool     `json:"registered"`
	Identity   Identity `json:"identity"`
}

// IdentityRequest 身份注册请求
type IdentityRequest struct {
	IdentityID string `json:"identity_id"`
	Address    string `json:"address"`
	OrgID      string `json:"org_id"`
	Role       string `json:"role"`
	Name       string `json:"name"`
}

// IdentityIDRequest 身份编号请求
type IdentityIDRequest struct {
	IdentityID string `json:"identity_id"`
}

// getIdentityTxContext 获取原始调用者上下文
func getIdentityTxContext() (string, string, string, error) {
	address, err := sdk.Instance.Origin()
	if err != nil {
		return "", "", "", err
	}
	if address == "" {
		return "", "", "", errors.New(ErrPermissionDenied)
	}

	orgID, err := sdk.Instance.GetSenderOrgId()
	if err != nil {
		return "", "", "", err
	}

	nativeRole, err := sdk.Instance.GetSenderRole()
	if err != nil {
		return "", "", "", err
	}

	return address, orgID, nativeRole, nil
}

// getIdentityTimestamp 获取交易时间戳
func getIdentityTimestamp() (int64, error) {
	value, err := sdk.Instance.GetTxTimeStamp()
	if err != nil {
		return 0, err
	}

	timestamp, err := strconv.ParseInt(value, 10, 64)
	if err != nil {
		return 0, err
	}

	return timestamp, nil
}

// readIdentityByAddress 根据链上地址查询身份
func readIdentityByAddress(address string) (*Identity, bool, error) {
	data, err := getRawIdentityState(KeyAuthIdentity, address)
	if err != nil {
		return nil, false, err
	}

	if len(data) == 0 {
		return nil, false, nil
	}

	var identity Identity
	if err := json.Unmarshal(data, &identity); err != nil {
		return nil, false, errors.New(ErrStateCorrupted)
	}
	if identity.Address != address || validateID(identity.IdentityID) != nil {
		return nil, false, errors.New(ErrStateCorrupted)
	}
	indexedAddress, err := getRawIdentityState(KeyAuthIdxIdentityID, identity.IdentityID)
	if err != nil {
		return nil, false, errors.New(ErrIdentityRead)
	}
	if string(indexedAddress) != address {
		return nil, false, errors.New(ErrStateCorrupted)
	}

	return &identity, true, nil
}

// readIdentityByID 根据身份编号查询身份
func readIdentityByID(identityID string) (*Identity, bool, error) {
	addressData, err := getRawIdentityState(
		KeyAuthIdxIdentityID,
		identityID,
	)
	if err != nil {
		return nil, false, err
	}

	if len(addressData) == 0 {
		return nil, false, nil
	}

	address := string(addressData)
	identity, exists, err := readIdentityByAddress(address)
	if err != nil || !exists {
		return identity, exists, err
	}
	if identity.Address != address || identity.IdentityID != identityID {
		return nil, false, errors.New(ErrStateCorrupted)
	}
	if err := validateID(identity.IdentityID); err != nil {
		return nil, false, errors.New(ErrStateCorrupted)
	}
	return identity, true, nil
}

// writeIdentity 保存身份及身份编号索引
func writeIdentity(identity *Identity) error {
	data, err := json.Marshal(identity)
	if err != nil {
		return err
	}

	if err := putRawIdentityState(
		KeyAuthIdentity,
		identity.Address,
		data,
	); err != nil {
		return err
	}

	if err := putRawIdentityState(
		KeyAuthIdxIdentityID,
		identity.IdentityID,
		[]byte(identity.Address),
	); err != nil {
		return err
	}

	return nil
}

// validateBootstrapAdmin 校验首任管理员的固定身份
func validateBootstrapAdmin(
	address string,
	orgID string,
	nativeRole string,
	expectedAddress string,
) error {

	if expectedAddress == "" {
		return errors.New(ErrPermissionDenied)
	}

	// 调用者地址不能为空
	if address == "" {
		return errors.New(ErrPermissionDenied)
	}

	// 必须属于指定组织
	if orgID != OrgExporter {
		return errors.New(ErrPermissionDenied)
	}

	// 必须具备长安链原生管理员角色
	if nativeRole != nativeAdminRole {
		return errors.New(ErrPermissionDenied)
	}

	// 必须与预先绑定的管理员地址完全一致
	if address != expectedAddress {
		return errors.New(ErrPermissionDenied)
	}

	return nil
}

// validateConfiguredAdmin 使用正式配置校验管理员
func validateConfiguredAdmin(
	address string,
	orgID string,
	nativeRole string,
) error {

	return validateBootstrapAdmin(
		address,
		orgID,
		nativeRole,
		bootstrapAdminAddress,
	)
}

func requireAdminIdentity() (*Identity, error) {
	address, orgID, nativeRole, err := getIdentityTxContext()
	if err != nil {
		return nil, err
	}

	return requireAdminIdentityForContext(address, orgID, nativeRole)
}

// 使用已获取的交易上下文校验管理员身份
func requireAdminIdentityForContext(address, orgID, nativeRole string) (*Identity, error) {
	if err := validateConfiguredAdmin(
		address,
		orgID,
		nativeRole,
	); err != nil {
		return nil, err
	}

	marker, err := getRawIdentityState(
		KeySystemConfig,
		adminInitializedField,
	)
	if err != nil {
		return nil, errors.New(ErrStateRead)
	}

	if len(marker) == 0 || string(marker) != address {
		return nil, errors.New(ErrPermissionDenied)
	}

	identity, exists, err := readIdentityByAddress(address)
	if err != nil {
		return nil, errors.New(ErrIdentityRead)
	}

	if !exists || identity == nil {
		return nil, errors.New(ErrIdentityNotFound)
	}

	if !identity.Enabled {
		return nil, errors.New(ErrIdentityDisabled)
	}

	if identity.Address != address ||
		identity.Role != RoleAdmin ||
		identity.OrgID != OrgExporter ||
		identity.IdentityID != adminIdentityID {

		return nil, errors.New(ErrPermissionDenied)
	}

	return identity, nil
}

// initializeAdmin 首次初始化业务管理员
func (c *CrossBorderTradeContract) initializeAdmin() protogo.Response {
	address, orgID, nativeRole, err := getIdentityTxContext()
	if err != nil {
		return sdk.Error(ErrPermissionDenied)
	}

	if err := validateConfiguredAdmin(
		address,
		orgID,
		nativeRole,
	); err != nil {
		return sdk.Error(err.Error())
	}

	marker, err := getRawIdentityState(
		KeySystemConfig,
		adminInitializedField,
	)
	if err != nil {
		return sdk.Error(ErrStateRead)
	}

	if len(marker) != 0 {
		return sdk.Error(ErrIdentityAlreadyExists)
	}

	_, exists, err := readIdentityByAddress(address)
	if err != nil {
		return sdk.Error(ErrIdentityRead)
	}
	if exists {
		return sdk.Error(ErrIdentityAlreadyExists)
	}

	_, exists, err = readIdentityByID(adminIdentityID)
	if err != nil {
		return sdk.Error(ErrIdentityRead)
	}
	if exists {
		return sdk.Error(ErrIdentityAlreadyExists)
	}

	timestamp, err := getIdentityTimestamp()
	if err != nil {
		return sdk.Error(ErrTxTimestamp)
	}

	admin := &Identity{
		IdentityID: adminIdentityID,
		Address:    address,
		OrgID:      OrgExporter,
		Role:       RoleAdmin,
		Name:       "System Administrator",
		Enabled:    true,
		CreatedAt:  timestamp,
		UpdatedAt:  timestamp,
	}

	if err := writeIdentity(admin); err != nil {
		return sdk.Error(ErrStateWrite)
	}

	if err := putRawIdentityState(
		KeySystemConfig,
		adminInitializedField,
		[]byte(address),
	); err != nil {
		return sdk.Error(ErrStateWrite)
	}

	return sdk.Success([]byte("admin initialized successfully"))
}

// getCallerInfo 获取当前调用者信息
func (c *CrossBorderTradeContract) getCallerInfo() protogo.Response {
	address, orgID, nativeRole, err := getIdentityTxContext()
	if err != nil {
		return sdk.Error(ErrInternal)
	}

	result := CallerInfo{
		Address:    address,
		OrgID:      orgID,
		NativeRole: nativeRole,
		Registered: false,
	}

	identity, exists, err := readIdentityByAddress(address)
	if err != nil {
		return sdk.Error(ErrIdentityRead)
	}

	if exists {
		result.Registered = true
		result.Identity = *identity
	}

	data, err := json.Marshal(result)
	if err != nil {
		return sdk.Error(ErrJSONEncode)
	}

	return sdk.Success(data)
}

// validateIdentityRegistration 校验身份注册参数
func validateIdentityRegistration(req *IdentityRequest) error {
	req.IdentityID = strings.TrimSpace(req.IdentityID)
	req.Address = strings.TrimSpace(req.Address)
	req.OrgID = strings.TrimSpace(req.OrgID)
	req.Role = strings.TrimSpace(req.Role)
	req.Name = strings.TrimSpace(req.Name)

	if validateID(req.IdentityID) != nil ||
		req.Address == "" ||
		req.OrgID == "" ||
		req.Role == "" ||
		req.Name == "" {
		return errors.New(ErrInvalidArgument)
	}

	if strings.Contains(req.IdentityID, ":") {
		return errors.New(ErrInvalidArgument)
	}

	switch req.Role {
	case RoleExporter:
		if req.OrgID != OrgExporter {
			return errors.New(ErrInvalidArgument)
		}
	case RoleImporter:
		if req.OrgID != OrgImporter {
			return errors.New(ErrInvalidArgument)
		}
	case RoleCarrier:
		if req.OrgID != OrgCarrier {
			return errors.New(ErrInvalidArgument)
		}
	case RoleBank:
		if req.OrgID != OrgBank {
			return errors.New(ErrInvalidArgument)
		}
	case RoleCustoms, RoleInspector, RoleAuditor:
	default:
		return errors.New(ErrInvalidArgument)
	}

	return nil
}

// registerIdentity 注册业务身份
func (c *CrossBorderTradeContract) registerIdentity() protogo.Response {
	if _, err := requireAdminIdentity(); err != nil {
		return sdk.Error(err.Error())
	}

	args := sdk.Instance.GetArgs()
	raw := args["request"]
	if len(raw) == 0 {
		return sdk.Error(ErrInvalidArgument)
	}

	var req IdentityRequest
	if err := rejectDuplicateJSONKeys(raw); err != nil {
		return sdk.Error(ErrJSONDecode)
	}
	if err := json.Unmarshal(raw, &req); err != nil {
		return sdk.Error(ErrJSONDecode)
	}

	if err := validateIdentityRegistration(&req); err != nil {
		return sdk.Error(err.Error())
	}

	_, exists, err := readIdentityByAddress(req.Address)
	if err != nil {
		return sdk.Error(ErrIdentityRead)
	}
	if exists {
		return sdk.Error(ErrIdentityAlreadyExists)
	}

	_, exists, err = readIdentityByID(req.IdentityID)
	if err != nil {
		return sdk.Error(ErrIdentityRead)
	}
	if exists {
		return sdk.Error(ErrIdentityAlreadyExists)
	}

	timestamp, err := getIdentityTimestamp()
	if err != nil {
		return sdk.Error(ErrTxTimestamp)
	}

	identity := &Identity{
		IdentityID: req.IdentityID,
		Address:    req.Address,
		OrgID:      req.OrgID,
		Role:       req.Role,
		Name:       req.Name,
		Enabled:    true,
		CreatedAt:  timestamp,
		UpdatedAt:  timestamp,
	}

	if err := writeIdentity(identity); err != nil {
		return sdk.Error(ErrStateWrite)
	}

	data, err := json.Marshal(identity)
	if err != nil {
		return sdk.Error(ErrJSONEncode)
	}

	return sdk.Success(data)
}

// getIdentity 查询身份
func (c *CrossBorderTradeContract) getIdentity() protogo.Response {
	args := sdk.Instance.GetArgs()
	identityID := strings.TrimSpace(string(args["identity_id"]))
	if validateID(identityID) != nil {
		return sdk.Error(ErrInvalidArgument)
	}
	callerAddress, callerOrg, callerNativeRole, err := getIdentityTxContext()
	if err != nil {
		return sdk.Error(ErrInternal)
	}
	var identity *Identity
	var exists bool
	if callerAddress == bootstrapAdminAddress {
		if _, adminErr := requireAdminIdentityForContext(callerAddress, callerOrg, callerNativeRole); adminErr != nil {
			switch adminErr.Error() {
			case ErrIdentityRead:
				return sdk.Error(ErrIdentityRead)
			case ErrStateRead:
				return sdk.Error(ErrStateRead)
			default:
				return sdk.Error(ErrPermissionDenied)
			}
		}
		identity, exists, err = readIdentityByID(identityID)
		if err != nil {
			return sdk.Error(ErrIdentityRead)
		}
		if !exists || identity == nil {
			return sdk.Error(ErrIdentityNotFound)
		}
	} else {
		identity, exists, err = readIdentityByAddress(callerAddress)
		if err != nil {
			return sdk.Error(ErrIdentityRead)
		}
		if !exists || identity == nil || identity.OrgID != callerOrg || identity.IdentityID != identityID {
			return sdk.Error(ErrPermissionDenied)
		}
	}
	data, err := json.Marshal(identity)
	if err != nil {
		return sdk.Error(ErrJSONEncode)
	}
	return sdk.Success(data)
}

// changeIdentityStatus 修改身份启用状态
func (c *CrossBorderTradeContract) changeIdentityStatus(
	enabled bool,
) protogo.Response {
	if _, err := requireAdminIdentity(); err != nil {
		return sdk.Error(err.Error())
	}

	args := sdk.Instance.GetArgs()
	identityID := strings.TrimSpace(string(args["identity_id"]))

	if identityID == "" {
		return sdk.Error(ErrInvalidArgument)
	}

	identity, exists, err := readIdentityByID(identityID)
	if err != nil {
		return sdk.Error(ErrIdentityRead)
	}
	if !exists {
		return sdk.Error(ErrIdentityNotFound)
	}

	// 系统管理员不可被禁用
	if identity.Role == RoleAdmin {
		return sdk.Error(ErrPermissionDenied)
	}

	if identity.Enabled == enabled {
		data, err := json.Marshal(identity)
		if err != nil {
			return sdk.Error(ErrJSONEncode)
		}
		return sdk.Success(data)
	}

	timestamp, err := getIdentityTimestamp()
	if err != nil {
		return sdk.Error(ErrTxTimestamp)
	}

	identity.Enabled = enabled
	identity.UpdatedAt = timestamp

	if err := writeIdentity(identity); err != nil {
		return sdk.Error(ErrStateWrite)
	}

	data, err := json.Marshal(identity)
	if err != nil {
		return sdk.Error(ErrJSONEncode)
	}

	return sdk.Success(data)
}

// enableIdentity 启用身份
func (c *CrossBorderTradeContract) enableIdentity() protogo.Response {
	return c.changeIdentityStatus(true)
}

// disableIdentity 禁用身份
func (c *CrossBorderTradeContract) disableIdentity() protogo.Response {
	return c.changeIdentityStatus(false)
}
