package fr.centralesupelec.thuv.repository;

import org.junit.jupiter.api.Test;
import org.springframework.data.jpa.repository.Query;

import java.lang.reflect.Method;
import java.util.List;

import static org.junit.jupiter.api.Assertions.assertEquals;
import static org.junit.jupiter.api.Assertions.assertNotNull;
import static org.junit.jupiter.api.Assertions.assertTrue;

/**
 * The enrolment count of every course comes from one grouped query: one row per course, holding the
 * course id and the number of enrolments. No database is reachable from the unit tests, so this
 * holds the shape of the query; the SQL it produces runs on the VM's PostgreSQL in the recette.
 */
class UserCourseRepositoryCountUsersQueryTest {

    private static Method countUsersByCourse() throws NoSuchMethodException {
        return UserCourseRepository.class.getMethod("countUsersByCourse");
    }

    @Test
    void theCountIsOneExplicitQuery() throws NoSuchMethodException {
        Query query = countUsersByCourse().getAnnotation(Query.class);

        assertNotNull(query, "countUsersByCourse must carry its own @Query");
    }

    @Test
    void theQueryCountsEnrolmentsGroupedByCourse() throws NoSuchMethodException {
        Query query = countUsersByCourse().getAnnotation(Query.class);
        assertNotNull(query, "countUsersByCourse must carry its own @Query");
        String jpql = query.value().replaceAll("\\s+", " ").toUpperCase();

        assertTrue(jpql.contains("FROM USERCOURSE"), jpql);
        assertTrue(jpql.contains("COUNT("), jpql);
        assertTrue(jpql.contains("GROUP BY"), jpql);
    }

    @Test
    void theRowsHaveTheShapeOfTheRecentUsersCount() throws NoSuchMethodException {
        assertEquals(List.class, countUsersByCourse().getReturnType());
        assertEquals(
                UserCourseRepository.class.getMethod("countRecentUsersByCourse", java.time.LocalDateTime.class)
                        .getGenericReturnType(),
                countUsersByCourse().getGenericReturnType()
        );
    }
}
