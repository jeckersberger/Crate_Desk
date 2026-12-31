package android.device;

import android.device.scanner.configuration.Triggering;

/** Placeholder: at runtime the firmware of the device provides the class with this name. */
public class ScanManager {
    public static final String ACTION_DECODE = "android.intent.ACTION_DECODE_DATA";
    public static final String BARCODE_STRING_TAG = "barcode_string";
    public static final String BARCODE_TYPE_TAG = "barcodeType";

    public boolean openScanner() { return false; }
    public boolean closeScanner() { return false; }
    public boolean startDecode() { return false; }
    public boolean stopDecode() { return false; }
    public boolean lockTrigger() { return false; }
    public boolean unlockTrigger() { return false; }
    public boolean switchOutputMode(int mode) { return false; }
    public void setTriggerMode(Triggering mode) { }
    public int setParameterInts(int[] ids, int[] values) { return -1; }
}
