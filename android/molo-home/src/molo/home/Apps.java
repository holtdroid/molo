package molo.home;

import android.content.BroadcastReceiver;
import android.content.Context;
import android.content.Intent;
import android.content.pm.PackageManager;
import android.content.pm.ResolveInfo;
import android.graphics.Bitmap;
import android.graphics.Canvas;
import android.graphics.drawable.Drawable;
import android.util.Base64;
import java.io.ByteArrayOutputStream;

public final class Apps extends BroadcastReceiver {
    private static final int ICON_PX = 192;

    @Override
    public void onReceive(Context context, Intent intent) {
        PackageManager pm = context.getPackageManager();
        String pkg = intent.getStringExtra("package");
        if (pkg != null) {
            try {
                setResultData(clean(pm.getApplicationLabel(pm.getApplicationInfo(pkg, 0)).toString()) + "\t" + png(pm.getApplicationIcon(pkg)));
            } catch (PackageManager.NameNotFoundException e) {
                setResultData("");
            }
            return;
        }
        StringBuilder out = new StringBuilder();
        Intent main = new Intent(Intent.ACTION_MAIN).addCategory(Intent.CATEGORY_LAUNCHER);
        for (ResolveInfo r : pm.queryIntentActivities(main, 0)) {
            out.append(r.activityInfo.packageName).append('\t')
                .append(clean(r.activityInfo.applicationInfo.loadLabel(pm).toString())).append('\n');
        }
        setResultData(out.toString());
    }

    private static String clean(String label) {
        return label.replaceAll("[\\t\\n\\r\"]", " ").trim();
    }

    private static String png(Drawable d) {
        Bitmap b = Bitmap.createBitmap(ICON_PX, ICON_PX, Bitmap.Config.ARGB_8888);
        d.setBounds(0, 0, ICON_PX, ICON_PX);
        d.draw(new Canvas(b));
        ByteArrayOutputStream out = new ByteArrayOutputStream();
        b.compress(Bitmap.CompressFormat.PNG, 100, out);
        return Base64.encodeToString(out.toByteArray(), Base64.NO_WRAP);
    }
}
