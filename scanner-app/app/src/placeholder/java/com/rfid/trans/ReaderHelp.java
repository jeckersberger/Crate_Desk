package com.rfid.trans;

/** Placeholder without the RFID driver: every connection attempt fails and the app reports that. */
public class ReaderHelp {
    public int ModuleType;
    public int Connect(String port, int baud, int log) { return -1; }
    public int DisConnect() { return -1; }
    public int GetReaderType() { return -1; }
    public int SetRfPower(byte power) { return -1; }
    public int SetWritePower(byte power) { return -1; }
    public int SetProfile(byte profile) { return -1; }
    public void SetCallBack(TagCallback callback) { }
    public ReaderParameter GetInventoryPatameter() { return new ReaderParameter(); }
    public void SetInventoryPatameter(ReaderParameter parameter) { }
    public int StartRead() { return -1; }
    public void StopRead() { }
    public String ReadData_G2(String epc, byte memory, int start, byte words, String password) { return null; }
}
