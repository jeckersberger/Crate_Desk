package com.rentflow.scanner.data.api

import com.google.gson.JsonObject
import com.google.gson.JsonParser
import com.rentflow.scanner.data.repository.ProjectRepository
import com.rentflow.scanner.data.repository.ScannerRepository
import io.mockk.mockk
import kotlinx.coroutines.test.runTest
import okhttp3.*
import okhttp3.MediaType.Companion.toMediaType
import okhttp3.ResponseBody.Companion.toResponseBody
import okio.Buffer
import org.junit.Assert.*
import org.junit.Test
import retrofit2.Retrofit
import retrofit2.converter.gson.GsonConverterFactory
import java.io.IOException

/** Real Retrofit/Gson wire format against the fields decoded by the project and customer services. */
class ProjectCustomerWireTest {
    private var status = 200
    private var answer = ""
    private var offline = false
    private lateinit var sent: Request
    private val retrofit = Retrofit.Builder().baseUrl("https://fixture.invalid/").addConverterFactory(GsonConverterFactory.create())
        .client(OkHttpClient.Builder().addInterceptor { chain ->
            sent = chain.request()
            if (offline) throw IOException("lost")
            Response.Builder().request(sent).protocol(Protocol.HTTP_1_1).code(status).message("x")
                .body(answer.toResponseBody("application/json".toMediaType())).build()
        }.build()).build()
    private val scanner = ScannerRepository(retrofit.create(ScannerApi::class.java), mockk(), mockk(), mockk(), mockk(), mockk())
    private val projects = ProjectRepository(retrofit.create(ProjectApi::class.java))
    private fun body(): JsonObject = Buffer().also { sent.body!!.writeTo(it) }.readUtf8().let { JsonParser.parseString(it).asJsonObject }

    @Test fun customerAddressUsesTheFieldNamesOfTheCustomerService() = runTest {
        status = 201; answer = """{"data":{"id":"c1","company_name":"Muster GmbH","billing_address_street":"Hauptstr. 1"},"error":null}"""
        val created = scanner.createCustomer(CreateCustomerRequest("Muster GmbH", "a@example.invalid", "0911 1", "Hauptstr. 1", "Nürnberg", "90402", "DE")).getOrThrow()
        assertEquals("c1", created.id); assertEquals("POST", sent.method); assertEquals("/api/v1/customers", sent.url.encodedPath)
        assertEquals(setOf("company_name", "email", "phone", "billing_address_street", "billing_address_city", "billing_address_zip", "billing_address_country"), body().keySet())
        assertEquals("90402", body()["billing_address_zip"].asString)
    }

    @Test fun customerSearchUsesTheSearchRouteAndDistinguishesNothingFoundFromFailure() = runTest {
        answer = """{"data":[{"id":"c1","company_name":"Müller & Söhne"}],"error":null}"""
        assertEquals("Müller & Söhne", scanner.searchCustomers("Mü & S").getOrThrow().single().company_name)
        assertEquals("/api/v1/customers/search", sent.url.encodedPath); assertEquals("Mü & S", sent.url.queryParameter("q"))
        answer = """{"data":[],"error":null}"""; assertTrue(scanner.searchCustomers("x").getOrThrow().isEmpty())
        answer = """{"data":null,"error":null}"""; assertTrue(scanner.searchCustomers("x").isFailure)
        status = 500; answer = """{"data":null,"error":{"code":"INTERNAL","message":"kaputt"}}"""; assertTrue(scanner.searchCustomers("x").isFailure)
        status = 403; assertTrue(scanner.searchCustomers("x").exceptionOrNull()!!.message!!.contains("Berechtigung"))
        offline = true; assertTrue(scanner.searchCustomers("x").exceptionOrNull()!!.message!!.contains("nicht erreichbar"))
    }

    @Test fun projectIsSentWithPlainVenueTextAndCalendarDays() = runTest {
        status = 201; answer = """{"data":{"id":"p1","name":"Fest","status":"inquiry"},"error":null}"""
        scanner.createProject(CreateProjectRequest("Fest", "c1", "Muster GmbH", venue_address = "Hauptstr. 1, 90402 Nürnberg", start_date = "2026-12-24", end_date = "2026-12-26")).getOrThrow()
        assertEquals("/api/v1/projects", sent.url.encodedPath)
        assertTrue(body()["venue_address"].asJsonPrimitive.isString); assertEquals("2026-12-24", body()["start_date"].asString)
        assertEquals(setOf("name", "customer_id", "contact_name", "venue_address", "start_date", "end_date"), body().keySet())
    }

    @Test fun lostAnswerWhileCreatingWarnsAboutPossibleDuplicate() = runTest {
        offline = true
        assertTrue(scanner.createProject(CreateProjectRequest("Fest")).exceptionOrNull()!!.message!!.contains("schon angelegt"))
        offline = false; status = 201; answer = """{"data":null,"error":null}"""
        assertTrue(scanner.createProject(CreateProjectRequest("Fest")).isFailure)
    }

    @Test fun projectListShowsCustomerFieldAndAcceptsOmittedTotalOfEmptyList() = runTest {
        answer = """{"data":[{"id":"p1","name":"Fest","status":"active","contact_name":"Muster GmbH","start_date":"2026-12-24T00:00:00Z"}],"meta":{"page":1,"per_page":100,"total":1},"error":null}"""
        assertEquals("Muster GmbH", projects.listProjects().getOrThrow().single().contact_name)
        answer = """{"data":[],"meta":{"page":1,"per_page":100},"error":null}"""
        assertTrue(projects.listProjects().getOrThrow().isEmpty())
        answer = """{"data":[{"id":"p1","name":"Fest","status":"active"}],"meta":{"page":1,"per_page":100},"error":null}"""
        assertTrue("A filled page without total may be incomplete", projects.listProjects().isFailure)
    }
}
