import java.io.File;
import java.nio.file.Files;
import org.apache.hadoop.hbase.HBaseConfiguration;
import org.apache.kerby.kerberos.kerb.server.SimpleKdcServer;
import org.apache.hadoop.security.UserGroupInformation;

// Run only in an isolated JVM with a disposable filesystem and no external network.
public final class LoginTest {
    public static void main(String[] args) throws Exception {
        File keytab = new File(Gateway.required("HB_KEYTAB"));
        Gateway.check(!keytab.exists());
        SimpleKdcServer kdc = new SimpleKdcServer();
        kdc.setWorkDir(Files.createTempDirectory("hb-kdc").toFile());
        kdc.setKdcHost("127.0.0.1");
        kdc.setKdcRealm("EXAMPLE.COM");
        kdc.setAllowTcp(true);
        kdc.setAllowUdp(false);
        kdc.setKdcTcpPort(18088);
        kdc.init();
        kdc.start();
        try {
            String principal = "fixture@EXAMPLE.COM";
            Gateway.check(principal.equals(Gateway.required("HB_PRINCIPAL")));
            kdc.createAndExportPrincipals(keytab, principal);
            var conf = HBaseConfiguration.create();
            conf.set("hbase.security.authentication", "kerberos");
            conf.set("hadoop.security.authentication", "kerberos");
            conf.setBoolean("hbase.security.authorization", true);
            conf.setBoolean("hbase.cluster.distributed", true);
            conf.set("hbase.rpc.protection", "privacy");
            Gateway.login(conf);
            var user = UserGroupInformation.getLoginUser();
            Gateway.check(user.isFromKeytab() && principal.equals(user.getUserName()));
            user.checkTGTAndReloginFromKeytab();
            System.out.println("PASS: Kerberos login with a disposable Kerby KDC");
        } finally {
            kdc.stop();
            Files.deleteIfExists(keytab.toPath());
        }
    }
}
