package com.rentflow.scanner.data.api

import com.rentflow.scanner.R
import com.rentflow.scanner.i18n.text
import java.io.IOException
import java.net.SocketTimeoutException
import javax.net.ssl.SSLException
import okhttp3.Interceptor
import okhttp3.Response

/** Screens show the message of a failed request; technical English network texts help nobody in the warehouse. */
class ConnectionErrorInterceptor : Interceptor {
    override fun intercept(chain: Interceptor.Chain): Response = try {
        chain.proceed(chain.request())
    } catch (e: IOException) {
        throw IOException(when (e) {
            is SocketTimeoutException -> text(R.string.server_not_responding_check_connection_try)
            is SSLException -> text(R.string.no_secure_connection_server_check_address)
            else -> text(R.string.no_connection_server_check_wi_fi)
        }, e)
    }
}
