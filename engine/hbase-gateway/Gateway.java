import com.fasterxml.jackson.core.JsonParser;
import com.fasterxml.jackson.databind.JsonNode;
import com.fasterxml.jackson.databind.ObjectMapper;
import java.io.*;
import java.lang.reflect.InvocationTargetException;
import java.lang.reflect.Proxy;
import java.net.InetSocketAddress;
import java.nio.ByteBuffer;
import java.nio.file.Files;
import java.nio.file.Path;
import java.security.*;
import java.security.cert.CertificateFactory;
import java.util.*;
import java.util.concurrent.*;
import javax.net.ssl.*;
import org.apache.hadoop.conf.Configuration;
import org.apache.hadoop.hbase.HBaseConfiguration;
import org.apache.hadoop.hbase.security.UserProvider;
import org.apache.hadoop.hbase.client.*;
import org.apache.hadoop.hbase.thrift2.ThriftHBaseServiceHandler;
import org.apache.hadoop.hbase.thrift2.generated.*;
import org.apache.hadoop.hbase.util.Bytes;
import org.apache.hadoop.security.UserGroupInformation;
import org.apache.thrift.protocol.TBinaryProtocol;
import org.apache.thrift.transport.TIOStreamTransport;

/** One fixed identity and namespace per listener. No request-supplied credentials. */
public final class Gateway {
    static final ObjectMapper JSON = new ObjectMapper().enable(JsonParser.Feature.STRICT_DUPLICATE_DETECTION);
    static final String NS = required("HB_NAMESPACE");
    static final String ROLE = required("HB_ROLE");
    static final String AUTH = required("HB_AUTH");
    static final String CLUSTER = required("HB_CLUSTER");
    static final int LIMIT = 32768;
    private static final Object COMMIT = new Object();

    static void check(boolean ok) {
        if (!ok) throw new IllegalArgumentException("gateway policy or state mismatch");
    }

    static String required(String key) {
        String value = System.getenv(key);
        if (value == null || value.isBlank()) throw new IllegalArgumentException(key);
        return value;
    }

    private static SSLServerSocket listen() throws Exception {
        KeyStore server = KeyStore.getInstance("PKCS12");
        char[] password = Files.readString(Path.of(required("HB_PASSWORD_FILE"))).stripTrailing().toCharArray();
        try (InputStream in = Files.newInputStream(Path.of(required("HB_KEYSTORE")))) {
            server.load(in, password);
        }
        KeyManagerFactory keys = KeyManagerFactory.getInstance(KeyManagerFactory.getDefaultAlgorithm());
        keys.init(server, password);
        Arrays.fill(password, '\0');
        KeyStore clients = KeyStore.getInstance("PKCS12");
        clients.load(null, null);
        try (InputStream in = Files.newInputStream(Path.of(required("HB_CLIENT_CA")))) {
            clients.setCertificateEntry("engine", CertificateFactory.getInstance("X.509").generateCertificate(in));
        }
        TrustManagerFactory trust = TrustManagerFactory.getInstance(TrustManagerFactory.getDefaultAlgorithm());
        trust.init(clients);
        SSLContext context = SSLContext.getInstance("TLSv1.3");
        context.init(keys.getKeyManagers(), trust.getTrustManagers(), null);
        SSLServerSocket socket = (SSLServerSocket) context.getServerSocketFactory().createServerSocket();
        socket.setEnabledProtocols(new String[]{"TLSv1.3"});
        socket.setNeedClientAuth(true);
        socket.bind(new InetSocketAddress(required("HB_BIND"), Integer.parseInt(required("HB_PORT"))));
        return socket;
    }

    static void login(Configuration conf) throws Exception {
        check(NS.matches("[A-Za-z0-9_]{1,128}") && !NS.equalsIgnoreCase("hbase"));
        check(Set.of("read", "dml", "ddl", "admin").contains(ROLE));
        check(conf.getBoolean("hbase.security.authorization", false));
        check(AUTH.equals(conf.get("hbase.security.authentication")));
        conf.setBoolean("hbase.ipc.client.fallback-to-simple-auth-allowed", false);
        conf.setBoolean("ipc.client.fallback-to-simple-auth-allowed", false);
        UserGroupInformation.setConfiguration(conf);
        if (AUTH.equals("kerberos")) {
            check(UserGroupInformation.isSecurityEnabled() && conf.getBoolean("hbase.cluster.distributed", false));
            check("privacy".equals(conf.get("hbase.rpc.protection")));
            UserGroupInformation.loginUserFromKeytab(required("HB_PRINCIPAL"), required("HB_KEYTAB"));
            check(UserGroupInformation.getLoginUser().hasKerberosCredentials());
        } else {
            check(AUTH.equals("simple") && "true".equals(System.getenv("HB_ISOLATED_TEST")));
        }
    }

    // Keep the existing Thrift projection for read/DML/additive DDL. Never
    // expose the full upstream service (including administrative methods).
    private static THBaseService.Processor<THBaseService.Iface> processor(Configuration conf) throws Exception {
        Set<String> methods = new HashSet<>(Set.of("getTableNamesByNamespace", "getClusterId"));
        switch (ROLE) {
            case "admin": return null;
            case "read": methods.addAll(Set.of("get", "getScannerResults", "getTableDescriptor")); break;
            case "dml": methods.addAll(Set.of("put", "deleteSingle")); break;
            case "ddl": methods.addAll(Set.of("tableExists", "getTableDescriptor", "createTable", "addColumnFamily")); break;
        }
        if (ROLE.equals("dml")) check(!conf.getBoolean("hbase.thrift.readonly", false));
        ThriftHBaseServiceHandler service = new ThriftHBaseServiceHandler(conf, UserProvider.instantiate(conf));
        check(CLUSTER.equals(service.getClusterId()));
        THBaseService.Iface restricted = (THBaseService.Iface) Proxy.newProxyInstance(
            Gateway.class.getClassLoader(), new Class<?>[]{THBaseService.Iface.class}, (proxy, method, args) -> {
                check(methods.contains(method.getName()));
                if (args != null && args.length > 0) {
                    Object target = args[0];
                    if (target instanceof TTableDescriptor) target = ((TTableDescriptor) target).getTableName();
                    if (target instanceof TTableName) check(NS.equals(Bytes.toString(((TTableName) target).getNs())));
                    else if (target instanceof ByteBuffer) {
                        String table = Bytes.toString(Bytes.getBytes((ByteBuffer) target));
                        check(table.startsWith(NS + ":"));
                    } else check(NS.equals(target));
                }
                try { return method.invoke(service, args); }
                catch (InvocationTargetException e) { throw e.getCause(); }
            });
        return new THBaseService.Processor<>(restricted);
    }

    static JsonNode read(DataInputStream in) throws IOException {
        int n = in.readInt();
        check(n > 0 && n <= LIMIT);
        byte[] bytes = new byte[n];
        in.readFully(bytes);
        return JSON.readTree(bytes);
    }

    static void write(DataOutputStream out, Object value) throws IOException {
        byte[] bytes = JSON.writeValueAsBytes(value);
        check(bytes.length <= LIMIT);
        out.writeInt(bytes.length);
        out.write(bytes);
        out.flush();
    }

    private static void serve(SSLSocket socket, Connection connection, Configuration conf,
                              THBaseService.Processor<THBaseService.Iface> thrift) throws Exception {
        socket.setSoTimeout(15000);
        socket.startHandshake();
        if (AUTH.equals("kerberos")) UserGroupInformation.getLoginUser().checkTGTAndReloginFromKeytab();
        DataInputStream in = new DataInputStream(socket.getInputStream());
        DataOutputStream out = new DataOutputStream(socket.getOutputStream());
        try (Admin admin = connection.getAdmin()) {
            check(CLUSTER.equals(connection.getClusterId()));
            int servers = admin.getRegionServers().size();
            check(servers >= (AUTH.equals("kerberos") ? 2 : 1));
            write(out, Map.of("version", 1, "namespace", NS, "access", ROLE.equals("read") ? "" : ROLE,
                "auth", AUTH, "cluster", CLUSTER, "servers", servers,
                "distributed", conf.getBoolean("hbase.cluster.distributed", false)));
            if (thrift != null) {
                TBinaryProtocol protocol = new TBinaryProtocol(new TIOStreamTransport(in, out), true, true);
                for (int i = 0; i < 8; i++) thrift.process(protocol, protocol);
                return;
            }
            JsonNode command = read(in);
            AdminPlan plan = AdminPlan.prepare(admin, command);
            write(out, plan.evidence());
            JsonNode receipt = read(in); // EOF on probe/review is not an execution request.
            check(receipt.size() == 1 && plan.digest.equals(receipt.path("commit").textValue()));
            synchronized (COMMIT) {
                AdminPlan current = AdminPlan.prepare(admin, command);
                check(plan.digest.equals(current.digest));
                current.apply.run();
                write(out, Map.of("applied", true));
            }
        }
    }

    public static void main(String[] args) throws Exception {
        Configuration conf = HBaseConfiguration.create();
        login(conf);
        var thrift = processor(conf);
        var pool = new ThreadPoolExecutor(0, 8, 30, TimeUnit.SECONDS, new SynchronousQueue<>());
        try (Connection connection = ConnectionFactory.createConnection(conf); SSLServerSocket server = listen()) {
            check(CLUSTER.equals(connection.getClusterId()));
            while (true) {
                SSLSocket socket = (SSLSocket) server.accept();
                try {
                    pool.execute(() -> {
                        try (SSLSocket client = socket) { serve(client, connection, conf, thrift); }
                        catch (EOFException | org.apache.thrift.transport.TTransportException end) { /* peer closed */ }
                        catch (Exception failure) { System.err.println("Gateway request failed: " + failure.getClass().getSimpleName()); }
                    });
                } catch (RejectedExecutionException busy) { socket.close(); }
            }
        } finally { pool.shutdownNow(); }
    }
}
