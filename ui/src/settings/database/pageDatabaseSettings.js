import { settingsSidebar } from "../settingsSidebar";

export function pageDatabaseSettings(route) {
    app.store.title = "Database";

    const data = store({
        isLoading: true,
        isMigrating: false,
        dialect: "",
        location: "",
        targetType: "postgres",
        targetURL: "",
        lastResult: null,
    });

    async function loadDatabaseInfo() {
        data.isLoading = true;
        try {
            const info = await app.pb.send("/api/settings/database", {
                method: "GET",
            });
            data.dialect = info.dialect || "sqlite";
            data.location = info.location || "";
            data.targetType = data.dialect === "postgres" ? "sqlite" : "postgres";
        } catch (err) {
            app.checkApiError(err);
        }
        data.isLoading = false;
    }

    function submitMigrate(e) {
        e?.preventDefault();
        if (data.isMigrating || data.targetType === data.dialect) {
            return;
        }

        const targetLabel = data.targetType === "postgres" ? "PostgreSQL" : "SQLite";
        const msg = `Are you sure you want to migrate all tables and records to ${targetLabel}? `
            + `All write operations and background cron jobs will be paused until the migration completes.`;

        app.modals.confirm(msg, async () => {
            data.isMigrating = true;
            data.lastResult = null;
            try {
                const res = await app.pb.send("/api/settings/database/migrate", {
                    method: "POST",
                    body: {
                        targetType: data.targetType,
                        targetURL: data.targetURL,
                        confirm: true,
                    },
                });
                data.lastResult = res;
                app.toasts.success(
                    `Migrated ${res.migratedRows} rows across ${res.migratedTables} tables. Please restart PocketBase to switch to ${targetLabel}.`,
                );
                await loadDatabaseInfo();
            } catch (err) {
                app.checkApiError(err);
            }
            data.isMigrating = false;
        });
    }

    loadDatabaseInfo();

    return t.div(
        { pbEvent: "pageDatabaseSettings", className: "page" },
        settingsSidebar(),
        t.div(
            { className: "page-content full-height" },
            t.header(
                { className: "page-header" },
                t.nav(
                    { className: "breadcrumbs" },
                    t.div({ className: "breadcrumb-item" }, "Settings"),
                    t.div({ className: "breadcrumb-item" }, () => app.store.title),
                ),
            ),
            t.div(
                { className: "wrapper m-b-base" },
                t.div(
                    { className: "panel" },
                    t.div(
                        { className: "flex gap-10 m-b-sm", style: "align-items: center;" },
                        t.div({ className: "txt-lg" }, "Active Database Engine"),
                        app.components.refreshButton({
                            className: "btn sm transparent secondary circle",
                            onclick: loadDatabaseInfo,
                        }),
                    ),
                    () => {
                        if (data.isLoading) {
                            return t.div({ className: "txt-hint" }, "Loading database status...");
                        }

                        const isPostgres = data.dialect === "postgres";
                        return t.div(
                            { className: "flex gap-10", style: "align-items: center; flex-wrap: wrap;" },
                            t.span(
                                { className: `label ${isPostgres ? "info" : "success"}` },
                                isPostgres ? "PostgreSQL" : "SQLite",
                            ),
                            t.code({ className: "txt-sm" }, () => data.location),
                        );
                    },
                ),
                t.form(
                    {
                        className: "panel m-t-base",
                        onsubmit: submitMigrate,
                    },
                    t.div({ className: "txt-lg m-b-xs" }, "Switch & Migrate Database"),
                    t.div(
                        { className: "txt-sm txt-hint m-b-base" },
                        "Migrating copies all collections, schemas, and records to the target database. "
                            + "During migration, background jobs and write requests are paused.",
                    ),
                    t.div(
                        { className: "field m-b-sm" },
                        t.label({ htmlFor: "dbTargetType" }, "Target Database Type"),
                        t.select(
                            {
                                id: "dbTargetType",
                                value: () => data.targetType,
                                onchange: (e) => {
                                    data.targetType = e.target.value;
                                },
                                disabled: () => data.isMigrating,
                            },
                            t.option({
                                value: "postgres",
                                disabled: () => data.dialect === "postgres",
                            }, () => data.dialect === "postgres" ? "PostgreSQL (Active)" : "PostgreSQL"),
                            t.option({
                                value: "sqlite",
                                disabled: () => data.dialect === "sqlite",
                            }, () => data.dialect === "sqlite" ? "SQLite (Active)" : "SQLite"),
                        ),
                    ),
                    t.div(
                        { className: "field m-b-base" },
                        t.label(
                            { htmlFor: "dbTargetURL" },
                            () => data.targetType === "postgres"
                                ? "PostgreSQL Connection URL"
                                : "SQLite File Path (leave empty for default data.db)",
                        ),
                        t.input({
                            id: "dbTargetURL",
                            type: "text",
                            placeholder: () => data.targetType === "postgres"
                                ? "postgres://user:pass@localhost:5432/dbname?sslmode=disable"
                                : "./pb_data/data.db",
                            value: () => data.targetURL,
                            oninput: (e) => {
                                data.targetURL = e.target.value;
                            },
                            required: () => data.targetType === "postgres",
                            disabled: () => data.isMigrating,
                        }),
                    ),
                    () => {
                        if (!data.lastResult) {
                            return null;
                        }
                        return t.div(
                            { className: "alert success m-b-base" },
                            `Migration completed: ${data.lastResult.migratedRows} rows across ${data.lastResult.migratedTables} tables. `
                                + `Restart PocketBase to activate ${data.lastResult.targetType}.`,
                        );
                    },
                    t.div(
                        { className: "flex gap-10" },
                        t.button(
                            {
                                type: "submit",
                                className: () => `btn warning ${data.isMigrating ? "loading" : ""}`,
                                disabled: () => data.isMigrating,
                            },
                            t.i({ className: "ri-database-2-line", ariaHidden: true }),
                            t.span({ className: "txt" }, () => data.isMigrating ? "Migrating..." : "Migrate & Switch Database"),
                        ),
                    ),
                ),
            ),
            t.footer({ className: "page-footer" }, app.components.credits()),
        ),
    );
}
