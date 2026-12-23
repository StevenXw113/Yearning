import com.fasterxml.jackson.databind.JsonNode;
import java.security.MessageDigest;
import java.util.*;
import org.apache.hadoop.hbase.*;
import org.apache.hadoop.hbase.client.*;
import org.apache.hadoop.hbase.security.access.*;
import org.apache.hadoop.hbase.util.Bytes;
import org.apache.hadoop.security.UserGroupInformation;

/** A validated, single-use Admin action and a fingerprint of its live preconditions. */
final class AdminPlan {
    interface Action { void run() throws Exception; }
    final String digest;
    final List<String> families = new ArrayList<>();
    final Action apply;
    private static final String DESCRIPTION = "yearning.description";
    private static final Set<String> ALLOWED = Set.of(Gateway.required("HB_OPERATIONS").split(","));

    private AdminPlan(JsonNode request, Object state, Action apply) throws Exception {
        byte[] bytes = Gateway.JSON.writeValueAsBytes(List.of(Gateway.CLUSTER, Gateway.NS,
            UserGroupInformation.getLoginUser().getUserName(), request, state));
        digest = Bytes.toHex(MessageDigest.getInstance("SHA-256").digest(bytes));
        this.apply = apply;
    }

    Map<String, Object> evidence() { return Map.of("digest", digest, "families", families); }

    static AdminPlan prepare(Admin admin, JsonNode cmd) throws Exception {
        String op = cmd.path("op").asText();
        Gateway.check(ALLOWED.contains(op));
        String confirm = cmd.path("confirm").asText();
        switch (op) {
            case "create_namespace": case "modify_namespace": case "drop_namespace":
                Gateway.check(confirm.equals("namespace:" + Gateway.NS) && !Gateway.NS.equals("default"));
                return namespace(admin, cmd, op);
            case "set_balancer": case "set_normalizer":
                Gateway.check(confirm.equals("cluster:" + Gateway.CLUSTER) && cmd.path("enabled").isBoolean());
                boolean balancer = op.equals("set_balancer");
                boolean enabled = cmd.get("enabled").booleanValue();
                boolean before = balancer ? admin.isBalancerEnabled() : admin.isNormalizerEnabled();
                Gateway.check(before != enabled);
                return new AdminPlan(cmd, before, () -> {
                    if (balancer) admin.balancerSwitch(enabled, true);
                    else admin.normalizerSwitch(enabled);
                    Gateway.check(enabled == (balancer ? admin.isBalancerEnabled() : admin.isNormalizerEnabled()));
                });
            default: return table(admin, cmd, op, confirm);
        }
    }

    private static AdminPlan namespace(Admin admin, JsonNode cmd, String op) throws Exception {
        String ns = Gateway.NS;
        NamespaceDescriptor current = null;
        try { current = admin.getNamespaceDescriptor(ns); }
        catch (NamespaceNotFoundException absent) { Gateway.check(op.equals("create_namespace")); }
        boolean create = op.equals("create_namespace");
        Gateway.check(create == (current == null));
        Map<String, String> properties = create ? Map.of() : new TreeMap<>(current.getConfiguration());
        if (op.equals("drop_namespace")) {
            Gateway.check(admin.listTableNamesByNamespace(ns).length == 0);
            return new AdminPlan(cmd, properties, () -> admin.deleteNamespace(ns));
        }
        String description = cmd.path("description").asText();
        Gateway.check(!description.isBlank() && Bytes.toBytes(description).length <= 256);
        NamespaceDescriptor next = (create ? NamespaceDescriptor.create(ns) : NamespaceDescriptor.create(current))
            .addConfiguration(DESCRIPTION, description).build();
        return new AdminPlan(cmd, properties, () -> {
            if (create) admin.createNamespace(next);
            else admin.modifyNamespace(next);
            Gateway.check(description.equals(admin.getNamespaceDescriptor(ns).getConfigurationValue(DESCRIPTION)));
        });
    }

    private static AdminPlan table(Admin admin, JsonNode cmd, String op, String confirm) throws Exception {
        String table = cmd.path("table").asText();
        Gateway.check(table.matches("[A-Za-z0-9_][A-Za-z0-9_.-]{0,49}"));
        TableName name = TableName.valueOf(Gateway.NS, table);
        TableDescriptor descriptor = admin.getDescriptor(name);
        Gateway.check(admin.isTableEnabled(name) && admin.isTableAvailable(name));
        List<Object> state = new ArrayList<>();
        state.add(TableDescriptorBuilder.toByteArray(descriptor));
        // Bind region identities too, so an identical schema after truncate or
        // drop/recreate does not inherit an earlier approval.
        List<String> regions = new ArrayList<>();
        for (RegionInfo region : admin.getRegions(name)) regions.add(region.getEncodedName());
        Collections.sort(regions);
        Gateway.check(!regions.isEmpty());
        state.add(regions);
        Action apply;
        String target = Gateway.NS + ":" + table;
        switch (op) {
            case "drop_table": case "truncate_table":
                apply = () -> {
                    // After disable, any failure is indeterminate. Never retry,
                    // re-enable or roll back a possibly replaced table here.
                    admin.disableTable(name);
                    if (op.equals("drop_table")) {
                        admin.deleteTable(name);
                        Gateway.check(!admin.tableExists(name));
                    } else {
                        admin.truncateTable(name, true);
                        Gateway.check(admin.isTableEnabled(name));
                    }
                };
                break;
            case "drop_family": case "modify_family":
                String family = cmd.path("family").asText();
                target += ":" + family;
                byte[] key = Bytes.toBytes(family);
                ColumnFamilyDescriptor current = descriptor.getColumnFamily(key);
                Gateway.check(current != null);
                if (op.equals("drop_family")) {
                    Gateway.check(descriptor.getColumnFamilyCount() > 1);
                    apply = () -> {
                        admin.deleteColumnFamily(name, key);
                        Gateway.check(!admin.getDescriptor(name).hasColumnFamily(key));
                    };
                } else {
                    int versions = cmd.path("max_versions").asInt();
                    int ttl = cmd.path("ttl_seconds").asInt();
                    Gateway.check(versions >= 1 && versions <= 10 && ttl >= 60 && ttl <= 31536000
                        && versions >= current.getMinVersions());
                    ColumnFamilyDescriptor next = ColumnFamilyDescriptorBuilder.newBuilder(current)
                        .setMaxVersions(versions).setTimeToLive(ttl).build();
                    apply = () -> {
                        admin.modifyColumnFamily(name, next);
                        Gateway.check(next.equals(admin.getDescriptor(name).getColumnFamily(key)));
                    };
                }
                break;
            case "grant": case "revoke":
                String user = cmd.path("principal").asText();
                String action = cmd.path("action").asText();
                target += ":" + user + ":" + action;
                Gateway.check(user.matches("[A-Za-z0-9_][A-Za-z0-9_.-]{0,63}")
                    && !user.equals(UserGroupInformation.getLoginUser().getShortUserName())
                    && Set.of("READ", "WRITE").contains(action));
                Permission.Action right = Permission.Action.valueOf(action);
                Set<Permission.Action> rights = rights(admin, name, user);
                state.add(rights);
                boolean grant = op.equals("grant");
                Gateway.check(grant != rights.contains(right));
                UserPermission change = new UserPermission(user, Permission.newBuilder(name).withActions(right).build());
                apply = () -> {
                    if (grant) admin.grant(change, true);
                    else admin.revoke(change);
                    if (grant) rights.add(right); else rights.remove(right);
                    Gateway.check(rights.equals(rights(admin, name, user)));
                };
                break;
            default: throw new IllegalArgumentException("unknown operation");
        }
        Gateway.check(target.equals(confirm));
        AdminPlan plan = new AdminPlan(cmd, state, apply);
        for (ColumnFamilyDescriptor col : descriptor.getColumnFamilies()) plan.families.add(col.getNameAsString());
        return plan;
    }

    private static Set<Permission.Action> rights(Admin admin, TableName table, String user) throws Exception {
        Set<Permission.Action> result = EnumSet.noneOf(Permission.Action.class);
        var request = GetUserPermissionsRequest.newBuilder(table).withUserName(user).build();
        for (UserPermission entry : admin.getUserPermissions(request)) {
            if (!user.equals(entry.getUser()) || !(entry.getPermission() instanceof TablePermission)) continue;
            TablePermission permission = (TablePermission) entry.getPermission();
            if (table.equals(permission.getTableName()) && !permission.hasFamily() && !permission.hasQualifier()) {
                Collections.addAll(result, permission.getActions());
            }
        }
        return result;
    }
}
