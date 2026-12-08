package main

import (
	"context"
	"cross_border_trade_app/internal/accounts"
	"cross_border_trade_app/internal/chain"
	"cross_border_trade_app/internal/config"
	"cross_border_trade_app/internal/database"
	"cross_border_trade_app/internal/files"
	"cross_border_trade_app/internal/httpapi"
	"cross_border_trade_app/internal/operations"
	"encoding/json"
	"errors"
	"flag"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"
)

func policy(root string, demo bool) error {
	p := filepath.Join(root, "demo_password_policy.json")
	st, e := os.Lstat(p)
	if !demo {
		if accounts.PasswordMode != "standard" || !os.IsNotExist(e) {
			return errors.New("standard server refuses demo database or uncertain policy")
		}
		return nil
	}
	if accounts.PasswordMode != "local_demo" || e != nil || !st.Mode().IsRegular() || st.Mode().Perm()&0077 != 0 || st.Size() > 4096 {
		return errors.New("explicit local demo policy required")
	}
	raw, e := os.ReadFile(p)
	if e != nil {
		return e
	}
	var v struct {
		Mode       string `json:"mode"`
		Min        int    `json:"minimum_characters"`
		Scope      string `json:"scope"`
		Production bool   `json:"production_ready"`
		Reset      bool   `json:"require_all_passwords_reset_before_remote_or_production"`
	}
	if json.Unmarshal(raw, &v) != nil || v.Mode != "local_demo" || v.Min != 3 || v.Scope != "loopback_only" || v.Production || !v.Reset {
		return errors.New("invalid local demo policy")
	}
	return nil
}
func envOrDefault(name, fallback string) string {
	if value := os.Getenv(name); value != "" {
		return value
	}
	return fallback
}

func run(log *slog.Logger) error {
	home, e := os.UserHomeDir()
	if e != nil {
		return e
	}
	addr := flag.String("listen", "127.0.0.1:8080", "loopback only")
	root := flag.String("data-root", filepath.Join(home, "cross_border_trade_app_data"), "private data root")
	snapshot := flag.String("snapshot", envOrDefault("CHAINTRADE_SNAPSHOT", filepath.Join(home, ".config/chaintrade/final_snapshot.json")), "frozen snapshot")
	sdkDir := flag.String("sdk-dir", envOrDefault("CHAINMAKER_SDK_DIR", filepath.Join(home, "chainmaker-go/tools/cmc/testdata")), "SDK config directory")
	demo := flag.Bool("local-demo", false, "explicit isolated demo password mode")
	migrateOnly := flag.Bool("migrate-operations-only", false, "prepare schema and private file directories without serving")
	writes := flag.Bool("enable-order-writes", false, "explicitly enable typed order writes on local service")
	docWrites := flag.Bool("enable-document-writes", false, "explicitly enable typed contract document writes on local service")
	blWrites := flag.Bool("enable-bl-writes", false, "explicitly enable typed BL writes on local service")
	lcWrites := flag.Bool("enable-lc-writes", false, "explicitly enable typed LC writes on local service")
	grantWrites := flag.Bool("enable-regulatory-writes", false, "explicitly enable regulatory grants")
	shipmentWrites := flag.Bool("enable-shipment-writes", false, "explicitly enable shipment writes")
	inspectionWrites := flag.Bool("enable-inspection-writes", false, "explicitly enable inspection writes")
	customsWrites := flag.Bool("enable-customs-writes", false, "explicitly enable customs writes")
	originWrites := flag.Bool("enable-origin-writes", false, "explicitly enable origin writes")
	presentationWrites := flag.Bool("enable-presentation-writes", false, "explicitly enable presentation and simulated settlement writes")
	deliveryWrites := flag.Bool("enable-delivery-writes", false, "explicitly enable goods delivery")
	flag.Parse()
	if flag.NArg() != 0 {
		return errors.New("unexpected argument")
	}
	host, _, e := net.SplitHostPort(*addr)
	if e != nil || host != "127.0.0.1" {
		return errors.New("loopback required")
	}
	if _, e = os.Lstat(filepath.Join(*root, "database", "app.db")); e != nil {
		return errors.New("existing database required")
	}
	if e = policy(*root, *demo); e != nil {
		return e
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	cfg, e := config.Load(*snapshot, *sdkDir)
	if e != nil {
		return e
	}
	db, e := database.Open(ctx, *root)
	if e != nil {
		return e
	}
	defer db.Close()
	store := accounts.Store{DB: db}
	if e = store.CheckBindings(ctx, cfg.Bindings); e != nil {
		return e
	}
	fileStore, e := files.Open(db, *root)
	if e != nil {
		return e
	}
	if e = database.Migrate(ctx, db); e != nil {
		return e
	}
	if *migrateOnly {
		return database.Check(ctx, db)
	}
	mgr := chain.New(cfg.Bindings, chain.SDKFactory, true)
	defer mgr.Close()
	auth, e := accounts.NewAuth(store, chain.AuthChecker(mgr))
	if e != nil {
		return e
	}
	l, e := net.Listen("tcp", *addr)
	if e != nil {
		return e
	}
	defer l.Close()
	origin := "http://" + l.Addr().String()
	router := httpapi.NewAuthenticated(log, auth, origin)
	httpapi.RegisterProtectedReads(router, auth, mgr, origin)
	httpapi.RegisterFileUploads(router, auth, fileStore, origin)
	opStore := operations.Store{DB: db, Gateway: chain.NewTransactions(mgr, *writes)}
	orders := httpapi.OrderService{Queries: mgr, Files: fileStore, Operations: opStore}
	httpapi.RegisterOrderBusiness(router, auth, orders, origin)
	docs := httpapi.DocumentService{Orders: orders, Queries: mgr, Operations: operations.Store{DB: db, Gateway: chain.NewTransactions(mgr, *docWrites)}}
	httpapi.RegisterDocuments(router, auth, docs, origin)
	lc := httpapi.LCService{Documents: docs, Queries: mgr, Operations: operations.Store{DB: db, Gateway: chain.NewTransactions(mgr, *lcWrites)}}
	httpapi.RegisterLC(router, auth, lc, origin)
	bl := httpapi.BLService{LC: lc, Queries: mgr, Operations: operations.Store{DB: db, Gateway: chain.NewTransactions(mgr, *blWrites)}}
	httpapi.RegisterBL(router, auth, bl, origin)
	reg := httpapi.RegShipmentService{Queries: mgr, Files: fileStore, Grants: operations.Store{DB: db, Gateway: chain.NewTransactions(mgr, *grantWrites)}, Shipments: operations.Store{DB: db, Gateway: chain.NewTransactions(mgr, *shipmentWrites)}, BL: bl}
	httpapi.RegisterRegShipment(router, auth, reg, origin)
	ioService := httpapi.InspectionOriginService{Reg: reg, Queries: mgr, Files: fileStore, Inspections: operations.Store{DB: db, Gateway: chain.NewTransactions(mgr, *inspectionWrites)}, Origins: operations.Store{DB: db, Gateway: chain.NewTransactions(mgr, *originWrites)}}
	httpapi.RegisterInspectionOrigin(router, auth, ioService, origin)
	customs := httpapi.CustomsService{IO: ioService, Queries: mgr, Files: fileStore, Operations: operations.Store{DB: db, Gateway: chain.NewTransactions(mgr, *customsWrites)}}
	httpapi.RegisterCustoms(router, auth, customs, origin)
	presentation := httpapi.PresentationService{Customs: customs, Queries: mgr, Documents: mgr, Files: fileStore, Operations: operations.Store{DB: db, Gateway: chain.NewTransactions(mgr, *presentationWrites)}}
	httpapi.RegisterPresentation(router, auth, presentation, origin)
	delivery := httpapi.DeliveryService{Presentation: presentation, Queries: mgr, Files: fileStore, Operations: operations.Store{DB: db, Gateway: chain.NewTransactions(mgr, *deliveryWrites)}}
	httpapi.RegisterDelivery(router, auth, delivery, origin)
	httpapi.RegisterOperations(router, auth, opStore, origin, delivery.ReferenceStatus)
	srv := &http.Server{Handler: router, ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 60 * time.Second, WriteTimeout: 90 * time.Second, IdleTimeout: 30 * time.Second, MaxHeaderBytes: 16 << 10}
	done := make(chan error, 1)
	go func() { done <- srv.Serve(l) }()
	log.Info("listening", "address", l.Addr().String(), "password_mode", accounts.PasswordMode)
	select {
	case e = <-done:
		if !errors.Is(e, http.ErrServerClosed) {
			return e
		}
	case <-ctx.Done():
		c, cancel := context.WithTimeout(context.Background(), 75*time.Second)
		defer cancel()
		if e = srv.Shutdown(c); e != nil {
			_ = srv.Close()
			return e
		}
	}
	return nil
}
func main() {
	syscall.Umask(0077)
	log := slog.New(slog.NewJSONHandler(os.Stderr, nil))
	if e := run(log); e != nil {
		log.Error("server failed")
		os.Exit(1)
	}
}
