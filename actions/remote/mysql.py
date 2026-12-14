def mysql_scope(database, sql):
    dbname = "`" + database + "`"
    scope = dbname
    if "_" in database:
        # With pattern grants, an underscore would also match other databases.
        setting = sql("SHOW VARIABLES LIKE 'partial_revokes'").split()
        if not setting or setting[-1] == "OFF":
            scope = dbname.replace("_", "\\_")
        else:
            require(setting[-1] == "ON", "Check MySQL grant matching settings.")
    return scope
