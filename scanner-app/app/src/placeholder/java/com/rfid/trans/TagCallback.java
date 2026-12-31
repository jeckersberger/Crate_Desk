package com.rfid.trans;

/** Placeholder without the RFID driver. */
public interface TagCallback {
    void tagCallback(ReadTag tag);
    void StopReadCallBack();
}
